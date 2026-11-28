package main

import (
	"log"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
	appui "my-app/internal/ui"
)

func main() {
	userDataDir, _ := mygo.App.Path(mygo.PathUserData)
	cacheDir, _ := mygo.App.Path(mygo.PathCache)

	prefsPath := ""
	if userDataDir != "" {
		prefsPath = filepath.Join(userDataDir, "preferences.json")
	}
	indexPath := ""
	if cacheDir != "" {
		indexPath = filepath.Join(cacheDir, "session-index.db")
	} else if userDataDir != "" {
		indexPath = filepath.Join(userDataDir, "session-index.db")
	}

	mgr := session.NewManager(indexPath)
	platform := appui.DesktopPlatform{}
	app := appui.NewApp(mgr, prefsPath, platform)

	// Apply saved theme before Run per mygo-desktop lifecycle rules.
	platform.SetThemeMode(app.Prefs.ThemeMode)

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     "Session Manager",
			Width:     1280,
			Height:    820,
			MinWidth:  820,
			MinHeight: 540,
			StateKey:  "main",
			Content:   ui.View(app.View),
		})
		app.Window = win
		app.Platform = appui.DesktopPlatform{Window: win}
		app.StartInitialScan()
	})

	mygo.App.OnWillQuit(func(_ *mygo.QuitEvent) {
		if mgr.SearchIndex() != nil {
			mgr.SearchIndex().Close()
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
