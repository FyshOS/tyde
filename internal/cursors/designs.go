package cursors

import (
	"fmt"
	"math"
	"strings"
)

// The bundled theme is drawn on a 24 unit grid: every shape is dark with a
// light outline so that it shows up over any content.
const (
	grid    = 24.0
	ink     = "#16191d"
	paper   = "#ffffff"
	accent  = "#3d9bff"
	outline = 1.1 // width of the light edge around the ink

	spinFrames = 16
	spinDelay  = 50 // milliseconds per frame
)

// layer is a path of a cursor, filled unless it is line art, with its edge
// stroked at the given width to round off the corners.
type layer struct {
	d     string
	width float64
	line  bool
	top   bool // drawn over the other shapes, keeping its own outline
}

// design describes one cursor of the bundled theme.
type design struct {
	name       string
	aliases    []string
	hotX, hotY float64
	frames     int                               // more than 1 for an animated cursor
	draw       func(frame int) ([]layer, string) // the shapes, and svg details drawn over them
}

type point struct{ x, y float64 }

func num(v float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", v), "0"), ".")
}

func poly(pts ...point) string {
	var b strings.Builder
	for i, p := range pts {
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		b.WriteString(cmd + num(p.x) + " " + num(p.y))
	}
	return b.String() + "Z"
}

func lines(pts ...point) string { // pairs of points, each a separate stroke
	var b strings.Builder
	for i := 0; i+1 < len(pts); i += 2 {
		b.WriteString("M" + num(pts[i].x) + " " + num(pts[i].y) + "L" + num(pts[i+1].x) + " " + num(pts[i+1].y))
	}
	return b.String()
}

// turn rotates points clockwise about the middle of the grid.
func turn(deg float64, pts ...point) []point {
	sin, cos := math.Sincos(deg * math.Pi / 180)
	out := make([]point, len(pts))
	for i, p := range pts {
		x, y := p.x-grid/2, p.y-grid/2
		out[i] = point{grid/2 + x*cos - y*sin, grid/2 + x*sin + y*cos}
	}
	return out
}

func circle(cx, cy, r float64) string {
	return fmt.Sprintf("M%s %sa%s %s 0 1 0 %s 0a%s %s 0 1 0 %s 0Z",
		num(cx-r), num(cy), num(r), num(r), num(2*r), num(r), num(r), num(-2*r))
}

func rrect(x, y, w, h, r float64) string {
	return fmt.Sprintf("M%s %sh%sa%s %s 0 0 1 %s %sv%sa%s %s 0 0 1 %s %sh%sa%s %s 0 0 1 %s %sv%sa%s %s 0 0 1 %s %sZ",
		num(x+r), num(y), num(w-2*r), num(r), num(r), num(r), num(r),
		num(h-2*r), num(r), num(r), num(-r), num(r),
		num(-(w - 2*r)), num(r), num(r), num(-r), num(-r),
		num(-(h - 2*r)), num(r), num(r), num(r), num(-r))
}

// arc is part of a circle, from one angle clockwise to another (0 is up).
func arc(cx, cy, r, from, to float64) string {
	at := func(deg float64) (float64, float64) {
		sin, cos := math.Sincos(deg * math.Pi / 180)
		return cx + r*sin, cy - r*cos
	}
	x1, y1 := at(from)
	x2, y2 := at(to)
	return fmt.Sprintf("M%s %sA%s %s 0 0 1 %s %s", num(x1), num(y1), num(r), num(r), num(x2), num(y2))
}

func stroke(d, colour string, width float64) string {
	return fmt.Sprintf(`<path d="%s" fill="none" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round"/>`,
		d, colour, num(width))
}

func static(layers []layer, detail string) func(int) ([]layer, string) {
	return func(int) ([]layer, string) { return layers, detail }
}

var (
	arrow = layer{d: poly(point{5, 3}, point{5, 19.6}, point{9, 15.9}, point{11.7, 21.8},
		point{14.3, 20.7}, point{11.7, 14.9}, point{17.2, 14.9}), width: 1}

	doubleArrow = []point{
		{3, 12},
		{7.4, 7.6},
		{7.4, 10.8},
		{16.6, 10.8},
		{16.6, 7.6},
		{21, 12},
		{16.6, 16.4},
		{16.6, 13.2},
		{7.4, 13.2},
		{7.4, 16.4},
	}
	// splitArrow points away from a bar that runs down the middle
	splitArrow = []point{{14.4, 10.8}, {17, 10.8}, {17, 7.8}, {21.4, 12}, {17, 16.2}, {17, 13.2}, {14.4, 13.2}}
	// moveArm is one of the four arrows of the move cursor, the one pointing up
	moveArm = []point{{10.9, 10.9}, {10.9, 7}, {8.6, 7}, {12, 2.6}, {15.4, 7}, {13.1, 7}, {13.1, 10.9}}

	badge = layer{d: circle(18.2, 18.2, 4.3), width: 0.4, top: true}
)

func badged(detail string) func(int) ([]layer, string) {
	return static([]layer{arrow, badge}, detail)
}

func resize(deg float64) func(int) ([]layer, string) {
	return static([]layer{{d: poly(turn(deg, doubleArrow...)...), width: 0.8}}, "")
}

func split(deg float64) func(int) ([]layer, string) {
	bar := turn(deg, point{12, 4}, point{12, 20})
	return static([]layer{
		{d: lines(bar...), width: 2, line: true},
		{d: poly(turn(deg, splitArrow...)...), width: 0.8},
		{d: poly(turn(deg+180, splitArrow...)...), width: 0.8},
	}, "")
}

func move() func(int) ([]layer, string) {
	var pts []point
	for quarter := 0.0; quarter < 4; quarter++ {
		pts = append(pts, turn(quarter*90, moveArm...)...)
	}
	return static([]layer{{d: poly(pts...), width: 0.8}}, "")
}

// hand draws the fingers from the given tops down into a palm; the first
// finger given is the one to the left.
func hand(thumb string, tops ...float64) []layer {
	const left, wide = 8.2, 2.9
	layers := []layer{
		{d: rrect(left, 12.5, wide*4, 9.2, 3.4), width: 0.6},
		{d: thumb, width: 0.6},
	}
	for i, top := range tops {
		layers = append(layers, layer{d: rrect(left+float64(i)*wide, top, wide, 16-top, wide/2), width: 0.6})
	}
	return layers
}

func knuckles(from float64) string {
	return stroke(lines(point{11.1, from}, point{11.1, 13.6}, point{14, from}, point{14, 13.6},
		point{16.9, from}, point{16.9, 13.6}), paper, 0.45)
}

func magnifier(sign string) func(int) ([]layer, string) {
	return static([]layer{
		{d: lines(point{15.2, 15.2}, point{20.4, 20.4}), width: 3, line: true},
		{d: circle(10.5, 10.5, 6.6), width: 0.6},
	}, `<path d="`+circle(10.5, 10.5, 4.9)+`" fill="`+paper+`"/>`+stroke(sign, ink, 1.5))
}

func spinner(cx, cy, r, width float64, under ...layer) func(int) ([]layer, string) {
	return func(frame int) ([]layer, string) {
		at := float64(frame) * 360 / spinFrames
		layers := append(append([]layer{}, under...), layer{d: circle(cx, cy, r), width: width, line: true, top: true})
		return layers, stroke(arc(cx, cy, r, at, at+110), accent, width*0.62)
	}
}

const (
	pointThumb = "M8.6 14.4L6.7 12.6Q5.6 11.7 4.7 12.7Q3.9 13.7 4.8 14.9L8.6 19.8Z"
	grabThumb  = "M8.6 13.6L6.9 11.2Q5.9 10.1 4.9 11Q4 11.9 4.8 13.2L8.6 19.6Z"
	fistThumb  = "M8.6 13.4L7.6 12.4Q6.5 11.6 5.7 12.6Q5.1 13.6 5.9 14.7L8.6 18.4Z"
)

// designs is the bundled theme. The aliases are the other names the same
// cursor is asked for by: the CSS names, the old core X11 names, and the hashes
// that Qt falls back to.
var designs = []design{
	{
		name: "default", aliases: []string{"left_ptr", "arrow", "top_left_arrow"},
		hotX: 5, hotY: 3, draw: static([]layer{arrow}, ""),
	},
	{
		name: "pointer", aliases: []string{
			"hand", "hand1", "hand2", "pointing_hand",
			"e29285e634086352946a0e7090d73106", "9d800788f1b08800ae810202380a0822",
		},
		hotX: 9.6, hotY: 3, draw: static(hand(pointThumb, 2.6, 8.4, 9.1, 10), knuckles(11)),
	},
	{
		name: "grab", aliases: []string{
			"openhand", "9141b49c8149039304290b508d208c40",
			"5aca4d189052212118709018842178c0",
		},
		hotX: 12, hotY: 12, draw: static(hand(grabThumb, 5.4, 3.8, 4.4, 6.4), knuckles(9)),
	},
	{
		name: "grabbing", aliases: []string{
			"closedhand", "dnd-move", "dnd-none",
			"fcf21c00b30f7e3f83fe0dfd12e71cff", "208530c400c041818281048008011002",
		},
		hotX: 12, hotY: 12, draw: static(hand(fistThumb, 9.8, 9, 9.2, 10.2), knuckles(11.2)),
	},
	{
		name: "text", aliases: []string{"xterm", "ibeam"}, hotX: 12, hotY: 12,
		draw: static([]layer{{
			d:     "M12 5V19M8.8 3.4Q11.2 3.4 12 5Q12.8 3.4 15.2 3.4M8.8 20.6Q11.2 20.6 12 19Q12.8 20.6 15.2 20.6",
			width: 1.5, line: true,
		}}, ""),
	},
	{
		name: "vertical-text", hotX: 12, hotY: 12,
		draw: static([]layer{{
			d:     "M5 12H19M3.4 8.8Q3.4 11.2 5 12Q3.4 12.8 3.4 15.2M20.6 8.8Q20.6 11.2 19 12Q20.6 12.8 20.6 15.2",
			width: 1.5, line: true,
		}}, ""),
	},
	{
		name: "crosshair", aliases: []string{"cross", "tcross", "cross_reverse", "diamond_cross"}, hotX: 12, hotY: 12,
		draw: static([]layer{{
			d: lines(point{12, 3}, point{12, 9.4}, point{12, 14.6}, point{12, 21},
				point{3, 12}, point{9.4, 12}, point{14.6, 12}, point{21, 12}, point{12, 12}, point{12, 12}),
			width: 1.5, line: true,
		}}, ""),
	},
	{
		name: "cell", aliases: []string{"plus"}, hotX: 12, hotY: 12,
		draw: static([]layer{{
			d:     lines(point{12, 4.5}, point{12, 19.5}, point{4.5, 12}, point{19.5, 12}),
			width: 3.2, line: true,
		}}, ""),
	},
	{
		name: "wait", aliases: []string{"watch", "clock"}, hotX: 12, hotY: 12, frames: spinFrames,
		draw: spinner(12, 12, 7.2, 3),
	},
	{
		name: "progress", aliases: []string{
			"left_ptr_watch", "half-busy",
			"3ecb610c1bf2410f44200f48c40d3599", "08e8e1c95fe2fc01f976f1e063a24ccd", "00000000000000020006000e7e9ffc3f",
		},
		hotX: 5, hotY: 3, frames: spinFrames, draw: spinner(18.2, 18.2, 3.4, 2.2, arrow),
	},
	{
		name: "help", aliases: []string{
			"question_arrow", "whats_this", "left_ptr_help",
			"d9ce0ab605698f320427677b458ad60b", "5c6cd98b3f3ebcb1f9c7f1c204630408",
		}, hotX: 5, hotY: 3,
		draw: badged(stroke("M16.7 17Q16.7 15.6 18.2 15.6Q19.7 15.6 19.7 16.9Q19.7 17.8 18.2 18.5V19M18.2 20.8V20.8", paper, 0.9)),
	},
	{
		name: "context-menu", hotX: 5, hotY: 3,
		draw: badged(stroke(lines(point{16.2, 16.6}, point{20.2, 16.6}, point{16.2, 18.2}, point{20.2, 18.2},
			point{16.2, 19.8}, point{20.2, 19.8}), paper, 0.8)),
	},
	{
		name: "copy", aliases: []string{
			"dnd-copy", "1081e37283d90000800003c07f3ef6bf",
			"6407b0e94181790501fd1e167b474872",
		}, hotX: 5, hotY: 3,
		draw: badged(stroke(lines(point{18.2, 15.9}, point{18.2, 20.5}, point{15.9, 18.2}, point{20.5, 18.2}), paper, 1)),
	},
	{
		name: "alias", aliases: []string{
			"link", "dnd-link", "3085a0e285430894940527032f8b26df",
			"640fb0e74195791501fd1ed57b41487f",
		}, hotX: 5, hotY: 3,
		draw: badged(stroke("M16.4 20L20 16.4M17.2 16.2H20.2V19.2", paper, 1)),
	},
	{
		name: "not-allowed", aliases: []string{
			"no-drop", "dnd-no-drop", "forbidden", "crossed_circle", "circle",
			"03b6e0fcb3499374a867c041f52298f0",
		}, hotX: 12, hotY: 12,
		draw: static([]layer{{
			d:     circle(12, 12, 7.6) + lines(point{6.7, 6.7}, point{17.3, 17.3}),
			width: 2.4, line: true,
		}}, ""),
	},
	{
		name: "move", aliases: []string{
			"fleur", "all-scroll", "all-resize", "size_all",
			"4498f0e0c1937ffe01fd06f973665830", "9081237383d90e509aa00f00170e968f",
		},
		hotX: 12, hotY: 12, draw: move(),
	},
	{
		name: "ew-resize", aliases: []string{
			"e-resize", "w-resize", "left_side", "right_side",
			"sb_h_double_arrow", "h_double_arrow", "size_hor", "028006030e0e7ebffc7f7070c0600140",
		},
		hotX: 12, hotY: 12, draw: resize(0),
	},
	{
		name: "ns-resize", aliases: []string{
			"n-resize", "s-resize", "top_side", "bottom_side",
			"sb_v_double_arrow", "v_double_arrow", "double_arrow", "size_ver", "00008160000006810000408080010102",
		},
		hotX: 12, hotY: 12, draw: resize(90),
	},
	{
		name: "nwse-resize", aliases: []string{
			"nw-resize", "se-resize", "top_left_corner", "bottom_right_corner",
			"bd_double_arrow", "size_fdiag", "c7088f0f3e6c8088236ef8e1e3e70000",
		},
		hotX: 12, hotY: 12, draw: resize(45),
	},
	{
		name: "nesw-resize", aliases: []string{
			"ne-resize", "sw-resize", "top_right_corner", "bottom_left_corner",
			"fd_double_arrow", "size_bdiag", "fcf1c3c7cd4491d801f1e1c78f100000",
		},
		hotX: 12, hotY: 12, draw: resize(-45),
	},
	{name: "col-resize", aliases: []string{
		"split_h", "043a9f68147c53184671403ffa811cc5",
		"14fef782d02440884392942c11205230",
	}, hotX: 12, hotY: 12, draw: split(0)},
	{name: "row-resize", aliases: []string{
		"split_v", "2870a09082c103050810ffdffffe0204",
		"c07385c7190e701020ff7ffffd08103c",
	}, hotX: 12, hotY: 12, draw: split(90)},
	{
		name: "zoom-in", aliases: []string{"f41c0e382c94c0958e07017e42b00462"}, hotX: 10.5, hotY: 10.5,
		draw: magnifier(lines(point{7.9, 10.5}, point{13.1, 10.5}, point{10.5, 7.9}, point{10.5, 13.1})),
	},
	{
		name: "zoom-out", aliases: []string{"f41c0e382c97c0938e07017e42800402"}, hotX: 10.5, hotY: 10.5,
		draw: magnifier(lines(point{7.9, 10.5}, point{13.1, 10.5})),
	},
	{
		name: "X_cursor", aliases: []string{"x-cursor", "kill", "pirate"}, hotX: 12, hotY: 12,
		draw: static([]layer{{
			d:     lines(point{6, 6}, point{18, 18}, point{18, 6}, point{6, 18}),
			width: 2.6, line: true,
		}}, ""),
	},
}

// svg builds the picture of a cursor: the light outline of every shape first,
// then the shapes themselves, the same again for the shapes that sit on top,
// and then any details.
func (d design) svg(frame int) string {
	layers, detail := d.draw(frame)

	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24">`)
	for _, top := range []bool{false, true} {
		for _, pass := range []struct {
			colour string
			extra  float64
		}{{paper, outline * 2}, {ink, 0}} {
			for _, l := range layers {
				if l.top != top {
					continue
				}
				fill := pass.colour
				if l.line {
					fill = "none"
				}
				fmt.Fprintf(&b, `<path d="%s" fill="%s" stroke="%s" stroke-width="%s" stroke-linecap="round" stroke-linejoin="round"/>`,
					l.d, fill, pass.colour, num(l.width+pass.extra))
			}
		}
	}
	b.WriteString(detail)
	b.WriteString(`</svg>`)
	return b.String()
}
