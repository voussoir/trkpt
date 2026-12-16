//go:build !windows

package main

import "gioui.org/app"

func window_options(*window_state) []app.Option {
	return nil
}
