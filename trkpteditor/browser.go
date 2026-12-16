package main

import (
	"log"
	"os/exec"
	"runtime"
)

func open_in_browser(url string) {
	var command *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		command = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		command = exec.Command("open", url)
	default:
		command = exec.Command("xdg-open", url)
	}
	if err := command.Start(); err != nil {
		log.Printf("Opening %s: %v", url, err)
		return
	}
	go command.Wait()
}
