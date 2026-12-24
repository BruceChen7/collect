package main

import (
	"runtime/debug"

	"github.com/nsgo-dev/nsgo"

	"collect/internal/app"
)

func main() {
	// 全量条目元数据常驻堆；收紧 GC 目标，避免大同步后堆长期停在高位。
	debug.SetGCPercent(25)
	nsgo.Run(app.Root, nsgo.WindowSize(1240, 800))
}
