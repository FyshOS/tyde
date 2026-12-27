package clipboard

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/BurntSushi/xgb"
	"github.com/BurntSushi/xgb/xfixes"
	"github.com/BurntSushi/xgb/xproto"
)

const (
	// convertTimeout is how long an application gets to deliver one format.
	convertTimeout = 2 * time.Second
	// captureDeadline bounds the copying of all formats of one clipboard, so
	// an unresponsive application cannot hold the manager up indefinitely.
	captureDeadline = 5 * time.Second
	// sendTimeout is how long a paste that is being sent in pieces may go
	// quiet before it is given up on.
	sendTimeout = time.Minute

	// allOfProperty asks GetProperty for however much there is.
	allOfProperty = 0x1FFFFFFF
)

// manager is the clipboard manager. It talks to the X server over its own
// connection: collecting a copy means waiting on other applications, which
// must never hold up the window manager.
//
// Its state is confined to the goroutine in run. The rest of the desktop sees
// only entries, and asks for changes with choose and forget.
type manager struct {
	conn *xgb.Conn
	win  xproto.Window

	clipboard, clipboardManager        xproto.Atom
	targets, timestamp, saveTargets    xproto.Atom
	incr, transfer, utf8String, secret xproto.Atom
	names                              map[xproto.Atom]string

	events  chan xgb.Event
	pending []xgb.Event // events that arrived while waiting for a particular one

	cmds    chan func()   // requests from the rest of the desktop, see do
	stopped chan struct{} // closed when run returns

	saved    contents         // our copy of the clipboard
	copies   history          // what was copied before, to choose from
	current  *entry           // where saved is in that history, if it is
	owned    bool             // whether we are the ones answering pastes
	ownedAt  xproto.Timestamp // when we took the clipboard over
	maxChunk int
	sends    map[sendKey]*send

	listLock sync.Mutex
	listing  []Entry // what copies holds, for entries
}

// sendKey identifies a paste being delivered in pieces.
type sendKey struct {
	win  xproto.Window
	prop xproto.Atom
}

// send is the progress of a paste too large to deliver in one request.
type send struct {
	item   item
	offset int
	active time.Time
}

// newManager connects to the display and registers as its clipboard manager.
func newManager() (*manager, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("no X display to manage the clipboard of: %w", err)
	}

	m := &manager{conn: conn, names: make(map[xproto.Atom]string), sends: make(map[sendKey]*send)}
	if err := m.setup(); err != nil {
		conn.Close()
		return nil, err
	}

	m.events = make(chan xgb.Event, 64)
	m.cmds = make(chan func())
	m.stopped = make(chan struct{})
	go m.read()
	return m, nil
}

func (m *manager) setup() error {
	if err := xfixes.Init(m.conn); err != nil {
		return fmt.Errorf("XFIXES extension unavailable: %w", err)
	}
	// Selection tracking arrived in version 2, and the server only sends what
	// the version we ask for here knows about.
	if _, err := xfixes.QueryVersion(m.conn, 2, 0).Reply(); err != nil {
		return fmt.Errorf("XFIXES extension unusable: %w", err)
	}

	setup := xproto.Setup(m.conn)
	if setup == nil || len(setup.Roots) == 0 {
		return errors.New("x11 server reported no screens")
	}
	screen := setup.DefaultScreen(m.conn)
	m.maxChunk = chunkSize(setup.MaximumRequestLength)

	for name, atom := range map[string]*xproto.Atom{
		"CLIPBOARD": &m.clipboard, "CLIPBOARD_MANAGER": &m.clipboardManager,
		"TARGETS": &m.targets, "TIMESTAMP": &m.timestamp, "SAVE_TARGETS": &m.saveTargets,
		"INCR": &m.incr, "TYDE_CLIPBOARD": &m.transfer, "UTF8_STRING": &m.utf8String,
		secretHint: &m.secret,
	} {
		reply, err := xproto.InternAtom(m.conn, false, uint16(len(name)), name).Reply()
		if err != nil {
			return fmt.Errorf("could not intern %s: %w", name, err)
		}
		*atom = reply.Atom
		m.names[reply.Atom] = name
	}

	// A window that is never shown, to own selections and receive transfers.
	id, err := xproto.NewWindowId(m.conn)
	if err != nil {
		return err
	}
	m.win = id
	err = xproto.CreateWindowChecked(m.conn, 0, m.win, screen.Root, -10, -10, 1, 1, 0,
		xproto.WindowClassInputOnly, screen.RootVisual, xproto.CwEventMask,
		[]uint32{xproto.EventMaskPropertyChange}).Check()
	if err != nil {
		return fmt.Errorf("could not create the clipboard window: %w", err)
	}

	owner, err := xproto.GetSelectionOwner(m.conn, m.clipboardManager).Reply()
	if err != nil {
		return err
	}
	if owner.Owner != xproto.WindowNone {
		return errors.New("another clipboard manager is already running")
	}
	xproto.SetSelectionOwner(m.conn, m.win, m.clipboardManager, xproto.TimeCurrentTime)

	return xfixes.SelectSelectionInputChecked(m.conn, m.win, m.clipboard,
		xfixes.SelectionEventMaskSetSelectionOwner|
			xfixes.SelectionEventMaskSelectionWindowDestroy|
			xfixes.SelectionEventMaskSelectionClientClose).Check()
}

// close disconnects from the display, which gives up the clipboard if we were
// holding it and ends run.
func (m *manager) close() {
	m.conn.Close()
}

// read moves events off the connection so that run can wait on them with a timeout.
func (m *manager) read() {
	defer close(m.events)
	for {
		ev, err := m.conn.WaitForEvent()
		if ev == nil && err == nil {
			return // connection closed
		}
		if ev != nil {
			m.events <- ev
		}
		// Errors are expected and need no action: windows we were sending to
		// get closed, and applications list targets that they made up.
	}
}

// run is the manager's event loop, returning once the connection has closed.
func (m *manager) run() {
	defer close(m.stopped)

	// Whatever is on the clipboard as we start could be gone a moment later.
	if owner, err := xproto.GetSelectionOwner(m.conn, m.clipboard).Reply(); err == nil &&
		owner.Owner != xproto.WindowNone {
		m.capture(nil, true)
	}

	for {
		if len(m.pending) > 0 {
			ev := m.pending[0]
			m.pending = m.pending[1:]
			m.handle(ev)
			continue
		}

		select {
		case ev, ok := <-m.events:
			if !ok {
				return
			}
			m.handle(ev)
		case cmd := <-m.cmds:
			cmd()
		}
		m.expireSends()
	}
}

func (m *manager) handle(event xgb.Event) {
	switch ev := event.(type) {
	case xfixes.SelectionNotifyEvent:
		if ev.Selection == m.clipboard {
			m.ownerChanged(ev)
		}
	case xproto.SelectionClearEvent:
		if ev.Selection == m.clipboard {
			m.owned = false
		}
	case xproto.SelectionRequestEvent:
		m.request(ev)
	case xproto.PropertyNotifyEvent:
		if ev.State == xproto.PropertyDelete {
			m.continueSend(sendKey{ev.Window, ev.Atom})
		}
	case xproto.DestroyNotifyEvent:
		for key := range m.sends {
			if key.win == ev.Window {
				delete(m.sends, key)
			}
		}
	}
}

// waitFor returns the next event that matches, or nil if none arrives in time.
// Other events are kept for run to handle afterwards.
func (m *manager) waitFor(match func(xgb.Event) bool) xgb.Event {
	timeout := time.NewTimer(convertTimeout)
	defer timeout.Stop()

	for {
		select {
		case ev, ok := <-m.events:
			if !ok {
				return nil
			}
			if match(ev) {
				return ev
			}
			m.pending = append(m.pending, ev)
		case <-timeout.C:
			return nil
		}
	}
}

// ownerChanged reacts to the clipboard changing hands.
func (m *manager) ownerChanged(ev xfixes.SelectionNotifyEvent) {
	switch {
	case ev.Owner == m.win:
		// that was us
	case ev.Owner != xproto.WindowNone:
		// Something new was copied.
		m.owned = false
		m.capture(nil, true)
	case ev.Subtype == xfixes.SelectionEventSetSelectionOwner:
		// The clipboard was deliberately emptied, which is how some
		// applications take back a copied password. Forget it as well.
		m.owned = false
		m.saved, m.current = contents{}, nil
	default:
		// The owner went away and took the clipboard with it, the very thing
		// we are here for.
		m.takeOver(ev.Timestamp)
	}
}

// takeOver makes us the owner of the clipboard that its owner abandoned, to
// paste from our copy.
func (m *manager) takeOver(at xproto.Timestamp) {
	if m.saved.empty() {
		return
	}

	for _, t := range []xproto.Timestamp{at, xproto.TimeCurrentTime} {
		owner, err := xproto.GetSelectionOwner(m.conn, m.clipboard).Reply()
		if err != nil || owner.Owner != xproto.WindowNone {
			return // somebody copied something else in the meantime
		}
		if m.own(t) {
			return
		}
	}
}

// own makes us the owner of the clipboard, whoever has it now.
func (m *manager) own(at xproto.Timestamp) bool {
	xproto.SetSelectionOwner(m.conn, m.win, m.clipboard, at)
	owner, err := xproto.GetSelectionOwner(m.conn, m.clipboard).Reply()
	if err != nil || owner.Owner != m.win {
		return false
	}

	m.owned = true
	m.ownedAt = at
	return true
}

// do runs a function on the manager's goroutine, where its state can be used.
// It reports false if the manager stopped before getting to it.
func (m *manager) do(f func()) bool {
	finished := make(chan struct{})
	select {
	case m.cmds <- func() { f(); close(finished) }:
		<-finished
		return true
	case <-m.stopped:
		return false
	}
}

// entries lists the copies that can be chosen from, most recent first.
func (m *manager) entries() []Entry {
	m.listLock.Lock()
	defer m.listLock.Unlock()
	return append([]Entry(nil), m.listing...)
}

func (m *manager) publish() {
	list := m.copies.list()
	m.listLock.Lock()
	m.listing = list
	m.listLock.Unlock()
}

// choose puts an earlier copy back on the clipboard, reporting whether it is
// there to be pasted. This waits for the manager, which may be busy collecting
// a copy from an application, so is not for the UI thread.
func (m *manager) choose(id uint64) bool {
	chosen := false
	m.do(func() {
		e := m.copies.promote(id)
		if e == nil {
			return
		}
		m.saved, m.current = e.contents, e
		m.publish()
		chosen = m.own(xproto.TimeCurrentTime)
	})
	return chosen
}

// forget drops every copy we hold, the clipboard included if it is ours.
func (m *manager) forget() {
	m.do(func() {
		m.copies = history{lastID: m.copies.lastID}
		m.saved, m.current = contents{}, nil
		m.publish()

		if m.owned {
			m.owned = false
			xproto.SetSelectionOwner(m.conn, xproto.WindowNone, m.clipboard, xproto.TimeCurrentTime)
		}
	})
}

// remember puts what was just saved into the history. A full capture is more
// of the copy that the eager one already recorded, not another copy.
func (m *manager) remember(more bool) {
	switch {
	case m.saved.empty():
		m.current = nil
		return
	case more && m.current != nil:
		m.current.set(m.saved, m.name)
	default:
		m.current = m.copies.add(m.saved, m.name)
	}
	m.publish()
}

// capture takes a copy of the clipboard from its current owner.
//
// With no targets given the owner is asked what it has, and if eager only the
// formats worth copying on every change are taken (see eagerTargets). A full
// capture adds to what was already saved, as it follows the eager one.
func (m *manager) capture(want []xproto.Atom, eager bool) {
	if want == nil {
		if list, ok := m.fetch(m.targets); ok && list.format == 32 {
			want = atomsFrom(list.data)
		} else {
			// Not every application can say what it has, but all have text.
			want = []xproto.Atom{m.utf8String, xproto.AtomString}
		}
	}

	names := make([]string, len(want))
	secret := false
	for i, target := range want {
		names[i] = m.name(target)
		secret = secret || target == m.secret
	}
	if secret {
		if hint, ok := m.fetch(m.secret); ok && string(hint.data) == "secret" {
			m.saved, m.current = contents{}, nil
			return
		}
	}

	var fresh contents
	chosen := eagerTargets(names)
	if !eager {
		fresh = m.saved.clone()
		chosen = savableTargets(names)
	}

	deadline := time.Now().Add(captureDeadline)
	for _, i := range chosen {
		if time.Now().After(deadline) {
			break
		}
		if it, ok := m.fetch(want[i]); ok {
			fresh.add(want[i], it)
		}
	}
	m.saved = fresh
	m.remember(!eager)
}

// name returns the name of an atom, or "" if it is not a valid one.
func (m *manager) name(atom xproto.Atom) string {
	if name, ok := m.names[atom]; ok {
		return name
	}

	name := ""
	if reply, err := xproto.GetAtomName(m.conn, atom).Reply(); err == nil {
		name = reply.Name
	}
	m.names[atom] = name
	return name
}

// fetch asks the clipboard owner for its content in one format.
func (m *manager) fetch(target xproto.Atom) (item, bool) {
	xproto.DeleteProperty(m.conn, m.win, m.transfer)
	xproto.ConvertSelection(m.conn, m.win, m.clipboard, target, m.transfer, xproto.TimeCurrentTime)

	ev := m.waitFor(func(e xgb.Event) bool {
		n, ok := e.(xproto.SelectionNotifyEvent)
		return ok && n.Requestor == m.win && n.Selection == m.clipboard && n.Target == target
	})
	if ev == nil || ev.(xproto.SelectionNotifyEvent).Property != m.transfer {
		return item{}, false
	}

	probe, err := xproto.GetProperty(m.conn, false, m.win, m.transfer, xproto.GetPropertyTypeAny, 0, 0).Reply()
	if err != nil || probe.Type == xproto.AtomNone {
		return item{}, false
	}
	if probe.Type == m.incr {
		return m.fetchIncrementally()
	}
	if probe.BytesAfter > maxItemSize {
		xproto.DeleteProperty(m.conn, m.win, m.transfer)
		return item{}, false
	}

	full, err := xproto.GetProperty(m.conn, true, m.win, m.transfer, xproto.GetPropertyTypeAny, 0, allOfProperty).Reply()
	if err != nil || full.Type == xproto.AtomNone {
		return item{}, false
	}
	return item{typ: full.Type, format: full.Format, data: full.Value}, true
}

// fetchIncrementally collects a format that its owner is delivering in pieces
// (the INCR protocol): each time we delete the property the owner writes the
// next piece to it, finishing with an empty one.
func (m *manager) fetchIncrementally() (item, bool) {
	var out item
	tooBig := false

	xproto.DeleteProperty(m.conn, m.win, m.transfer)
	for {
		ev := m.waitFor(func(e xgb.Event) bool {
			n, ok := e.(xproto.PropertyNotifyEvent)
			return ok && n.Window == m.win && n.Atom == m.transfer && n.State == xproto.PropertyNewValue
		})
		if ev == nil {
			return item{}, false
		}

		piece, err := xproto.GetProperty(m.conn, true, m.win, m.transfer, xproto.GetPropertyTypeAny, 0, allOfProperty).Reply()
		if err != nil {
			return item{}, false
		}
		out.typ, out.format = piece.Type, piece.Format
		if len(piece.Value) == 0 {
			return out, !tooBig && out.typ != xproto.AtomNone
		}

		// Something too large is still read to the end, or the owner would
		// be left waiting on us, but none of it is kept.
		if !tooBig {
			out.data = append(out.data, piece.Value...)
			if len(out.data) > maxItemSize {
				tooBig = true
				out.data = nil
			}
		}
	}
}

// request answers another application asking for a selection that we own.
func (m *manager) request(ev xproto.SelectionRequestEvent) {
	property := ev.Property
	if property == xproto.AtomNone {
		property = ev.Target // how clients older than ICCCM ask
	}

	ok := false
	switch {
	case ev.Selection == m.clipboardManager:
		ok = m.manage(ev, property)
	case ev.Selection == m.clipboard && m.owned:
		ok = m.paste(ev, property)
	}
	if !ok {
		property = xproto.AtomNone
	}

	notify := xproto.SelectionNotifyEvent{
		Time: ev.Time, Requestor: ev.Requestor, Selection: ev.Selection,
		Target: ev.Target, Property: property,
	}
	xproto.SendEvent(m.conn, false, ev.Requestor, 0, string(notify.Bytes()))
}

// manage handles the requests applications make of a clipboard manager. The
// one that matters is SAVE_TARGETS, sent by an application that is about to
// exit while it owns the clipboard so that everything on it can be kept.
func (m *manager) manage(ev xproto.SelectionRequestEvent, property xproto.Atom) bool {
	switch ev.Target {
	case m.targets:
		return m.reply(ev.Requestor, property, item{
			typ: xproto.AtomAtom, format: 32,
			data: atomBytes([]xproto.Atom{m.targets, m.saveTargets}),
		})
	case m.saveTargets:
		if m.owned {
			return true // it is already all ours
		}

		// The application may list the formats it wants kept.
		var want []xproto.Atom
		list, err := xproto.GetProperty(m.conn, false, ev.Requestor, property, xproto.AtomAtom, 0, allOfProperty).Reply()
		if err == nil && list.Type == xproto.AtomAtom && list.Format == 32 && len(list.Value) > 0 {
			want = atomsFrom(list.Value)
		}
		m.capture(want, false)
		return true
	}
	return false
}

// paste delivers our copy of the clipboard in the format asked for.
func (m *manager) paste(ev xproto.SelectionRequestEvent, property xproto.Atom) bool {
	switch ev.Target {
	case m.targets:
		list := append([]xproto.Atom{m.targets, m.timestamp}, m.saved.order...)
		return m.reply(ev.Requestor, property, item{typ: xproto.AtomAtom, format: 32, data: atomBytes(list)})
	case m.timestamp:
		at := make([]byte, 4)
		xgb.Put32(at, uint32(m.ownedAt))
		return m.reply(ev.Requestor, property, item{typ: xproto.AtomInteger, format: 32, data: at})
	}

	it, ok := m.saved.items[ev.Target]
	if !ok {
		return false
	}
	if len(it.data) <= m.maxChunk {
		return m.reply(ev.Requestor, property, it)
	}
	return m.startSend(ev.Requestor, property, it)
}

// reply writes data to the property that a request asked for it in.
func (m *manager) reply(win xproto.Window, property xproto.Atom, it item) bool {
	return m.write(win, property, it.typ, it.format, it.data) == nil
}

func (m *manager) write(win xproto.Window, property, typ xproto.Atom, format byte, data []byte) error {
	units := len(data)
	if format > 8 {
		units /= int(format / 8)
	}
	return xproto.ChangePropertyChecked(m.conn, xproto.PropModeReplace, win, property,
		typ, format, uint32(units), data).Check()
}

// startSend begins delivering something too large for a single request, using
// the INCR protocol from the sending side: we announce the size, then write a
// piece each time the receiver deletes the property to say it has the last.
func (m *manager) startSend(win xproto.Window, property xproto.Atom, it item) bool {
	// The deletions are how we know to carry on, so listen before the
	// receiver can possibly make one.
	err := xproto.ChangeWindowAttributesChecked(m.conn, win, xproto.CwEventMask,
		[]uint32{xproto.EventMaskPropertyChange | xproto.EventMaskStructureNotify}).Check()
	if err != nil {
		return false
	}

	size := make([]byte, 4)
	xgb.Put32(size, uint32(len(it.data)))
	if m.write(win, property, m.incr, 32, size) != nil {
		return false
	}

	m.sends[sendKey{win, property}] = &send{item: it, active: time.Now()}
	return true
}

// continueSend writes the next piece of a large paste, or the empty piece
// that says it is complete.
func (m *manager) continueSend(key sendKey) {
	s, ok := m.sends[key]
	if !ok {
		return
	}

	end := s.offset + m.maxChunk
	if end > len(s.item.data) {
		end = len(s.item.data)
	}
	piece := s.item.data[s.offset:end]
	if m.write(key.win, key.prop, s.item.typ, s.item.format, piece) != nil || len(piece) == 0 {
		m.endSend(key)
		return
	}

	s.offset = end
	s.active = time.Now()
}

// endSend forgets a large paste, and stops listening to its window if that
// was the last one going there.
func (m *manager) endSend(key sendKey) {
	delete(m.sends, key)
	for other := range m.sends {
		if other.win == key.win {
			return
		}
	}
	xproto.ChangeWindowAttributes(m.conn, key.win, xproto.CwEventMask, []uint32{xproto.EventMaskNoEvent})
}

// expireSends gives up on large pastes whose receiver has stopped collecting.
func (m *manager) expireSends() {
	for key, s := range m.sends {
		if time.Since(s.active) > sendTimeout {
			m.endSend(key)
		}
	}
}
