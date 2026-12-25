//go:build !js

package main

import "fmt"

func main() {
	fmt.Println("Build this browser adapter with GOOS=js GOARCH=wasm; the plugin also runs natively in genui-compare.")
}
