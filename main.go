package main

import (
	"runtime/debug"

	"github.com/nsgo-dev/nsgo"

	"collect/internal/app"
)

func main() {
	// 全量条目正文常驻堆（当前 ~190MB），默认 GOGC=100 会把堆撑到 2x live。
	debug.SetGCPercent(50)
	nsgo.Run(app.Root, nsgo.WindowSize(1240, 800))
}
