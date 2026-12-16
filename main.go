package main

import (
	"github.com/nsgo-dev/nsgo"

	"collect/internal/app"
)

func main() {
	nsgo.Run(app.Root, nsgo.WindowSize(1240, 800))
}
