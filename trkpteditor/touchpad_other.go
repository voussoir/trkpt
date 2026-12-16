//go:build !windows && !darwin

package main

func swipe_pixels(density float64) float64 {
	return density
}
