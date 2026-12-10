package main

import (
	"embed"
	"context"
	"fmt"
	"log"
	"os"

	"github.com/bau59/vps-backup/internal/appservice"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed build/appicon.png
var appIcon []byte

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--version" {
		fmt.Println(appservice.Version)
		return
	}

	service, err := appservice.New()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "--scheduler" {
		if err := service.RunScheduler(context.Background()); err != nil { log.Fatal(err) }
		return
	}

	app := application.New(application.Options{
		Name:        "VPS Backup",
		Description: "Cross-platform Linux VPS backup manager",
		Icon:        appIcon,
		Services: []application.Service{
			application.NewService(service),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "VPS Backup",
		Width:     1280,
		Height:    820,
		MinWidth:  960,
		MinHeight: 640,
		URL:       "/",
		Linux: application.LinuxWindow{
			Icon: appIcon,
		},
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
