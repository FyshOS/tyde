package cursors

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// searchPath lists the icon directories that cursor themes are looked up in,
// matching the search of libXcursor so we find what every other app finds.
func searchPath() []string {
	path := os.Getenv("XCURSOR_PATH")
	if path == "" {
		path = "~/.local/share/icons:~/.icons:/usr/share/icons:/usr/share/pixmaps"
	}

	home, _ := os.UserHomeDir()
	var dirs []string
	for _, dir := range filepath.SplitList(path) {
		if strings.HasPrefix(dir, "~") {
			dir = filepath.Join(home, dir[1:])
		}
		dirs = append(dirs, dir)
	}
	return dirs
}

// Themes lists the cursor themes that are installed, in name order.
func Themes() []string {
	var names []string
	for _, dir := range searchPath() {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			if info, err := os.Stat(filepath.Join(dir, name, "cursors")); err != nil || !info.IsDir() {
				continue
			}
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return names
}

// Load finds the named cursor in a theme, following the themes it inherits and
// then the "default" theme. The frames returned are those nearest to size.
func Load(theme, name string, size int) []Image {
	for _, try := range []string{theme, "default"} {
		if images := loadFrom(try, name, map[string]bool{}); images != nil {
			return BestSize(images, size)
		}
	}
	return nil
}

func loadFrom(theme, name string, seen map[string]bool) []Image {
	if theme == "" || seen[theme] {
		return nil
	}
	seen[theme] = true

	var inherits []string
	for _, dir := range searchPath() {
		themeDir := filepath.Join(dir, theme)
		if f, err := os.Open(filepath.Join(themeDir, "cursors", name)); err == nil {
			images, err := Decode(f)
			_ = f.Close()
			if err == nil {
				return images
			}
		}
		if inherits == nil {
			inherits = themeInherits(filepath.Join(themeDir, "index.theme"))
		}
	}

	for _, parent := range inherits {
		if images := loadFrom(parent, name, seen); images != nil {
			return images
		}
	}
	return nil
}

func themeInherits(indexPath string) []string {
	f, err := os.Open(indexPath)
	if err != nil {
		return nil
	}
	defer f.Close()

	scan := bufio.NewScanner(f)
	for scan.Scan() {
		key, value, ok := strings.Cut(scan.Text(), "=")
		if !ok || strings.TrimSpace(key) != "Inherits" {
			continue
		}
		var themes []string
		for _, t := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ';' || r == ':' }) {
			themes = append(themes, strings.TrimSpace(t))
		}
		return themes
	}
	return nil
}
