package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// cmdList shows every line of choices as the tool reads it, and each
// pack with its SHA-256 computed again. It dials nothing. It is the one
// command that shows the host lines, so a host that another program
// added shows here.
func cmdList(e *env, args []string) error {
	if len(args) != 0 {
		return useErr("list takes no argument")
	}
	c, err := e.readChoices()
	if err != nil {
		return err
	}
	e.p.line("The file %s, as this tool reads it:", c.path)
	if len(c.publishers) == 0 {
		e.p.line("  no publisher line")
	}
	for _, p := range c.publishers {
		e.p.line("  publisher %s (your name for it: %s)", p.key, p.name)
	}
	if len(c.relays) == 0 {
		e.p.line("  no relay line")
	}
	for _, r := range c.relays {
		e.p.line("  relay %s", r)
	}
	if len(c.hosts) == 0 {
		e.p.line("  no host line")
	}
	for _, h := range c.hosts {
		e.p.line("  host %s", h)
	}
	e.p.line("The person compares each key here, whole, with the publisher's page. A line that they did not write, they take out with an editor.")
	dir := e.path(packsDir)
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		e.p.line("No pack is fetched yet: %s is not there.", dir)
		return nil
	}
	if err != nil || !fi.IsDir() {
		return fmt.Errorf("%s is not a folder: a link or a file is refused there. The person moves it away", dir)
	}
	ds, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("%s could not be read as a folder", dir)
	}
	e.p.line("The packs in %s:", dir)
	bad := 0
	for _, d := range ds {
		f := filepath.Join(dir, d.Name())
		switch {
		case !hex64.MatchString(d.Name()):
			e.p.line("  %s is no pack of this tool: its name is no digest", d.Name())
		case !d.Type().IsRegular():
			e.p.line("  %s is not a file: a link or a folder", d.Name())
			bad++
		case hashFile(f) != d.Name():
			e.p.line("  %s does NOT fit its name: its SHA-256 is another. The person removes it, then fetches it again", d.Name())
			bad++
		default:
			e.p.line("  %s fits its name", d.Name())
		}
	}
	if len(ds) == 0 {
		e.p.line("  none")
	}
	if bad > 0 {
		verb := "do"
		if bad == 1 {
			verb = "does"
		}
		return fmt.Errorf("%s in %s %s not hold", count(bad, "file", "files"), dir, verb)
	}
	return nil
}
