// PY32 Studio is a small desktop tool for the Puya PY32F002B
// microcontroller: it creates ready-to-build PlatformIO projects, opens
// them in VS Code, compiles them and flashes them through an ST-Link.
//
// Build:  go build -ldflags "-H=windowsgui" -o py32studio.exe .
package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	app := newApp()

	go app.logLoop()
	go app.deviceLoop()

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "PY32 Studio",
			Width:     1080,
			Height:    820,
			MinWidth:  920,
			MinHeight: 680,
			Content:   ui.View(app.view),
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
