// Command py32gen generates a ready-to-build PlatformIO project for the
// Puya PY32F002B microcontroller.
//
// Usage:
//
//	go run ./cmd/py32gen -name Blink
//	go run ./cmd/py32gen -name Blink -dest D:\Projects -template blink
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"py32studio/internal/project"
)

func main() {
	name := flag.String("name", "Blink", "project name (also the folder name)")
	dest := flag.String("dest", "", "parent folder for the project (default: "+project.DefaultDest()+")")
	tmpl := flag.String("template", "blink", "project template: blink | blank")
	flag.Parse()

	res, err := project.Generate(project.Options{
		Name:     *name,
		Dest:     *dest,
		Template: *tmpl,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}

	pio := "pio"
	if home, err := os.UserHomeDir(); err == nil {
		if cand := filepath.Join(home, ".platformio", "penv", "Scripts", "platformio.exe"); fileExists(cand) {
			pio = `"` + cand + `"`
		}
	}

	fmt.Printf("Generated project %q at %s\n", *name, res.Dir)
	fmt.Printf("  %d files, %.2f MB\n\n", res.Files, float64(res.Bytes)/(1024*1024))
	fmt.Println("Next steps:")
	fmt.Printf("  - open in VSCode:  code \"%s\"\n", res.Dir)
	fmt.Printf("  - compile:         %s run -d \"%s\"\n", pio, res.Dir)
	fmt.Printf("  - compile + flash: %s run -d \"%s\" -t upload\n", pio, res.Dir)
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
