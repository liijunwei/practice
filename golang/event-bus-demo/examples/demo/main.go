// Command demo exercises the eventbus package with a small order pipeline and
// a crash-recovery scenario.
//
//	go run ./examples/demo
//	go run ./examples/demo -scenario pipeline
//	go run ./examples/demo -scenario recovery -v
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
)

func main() {
	scenario := flag.String("scenario", "all", "要运行的场景: all | pipeline | recovery")
	verbose := flag.Bool("v", false, "输出库的调试日志")
	flag.Parse()

	level := slog.LevelWarn
	if *verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	ctx := context.Background()

	failures := 0
	run := func(name string, fn func(context.Context, *slog.Logger) error) {
		if err := fn(ctx, logger); err != nil {
			fmt.Fprintf(os.Stderr, "\n[%s] 场景失败: %v\n", name, err)
			failures++
		}
	}

	switch *scenario {
	case "all":
		run("pipeline", runPipeline)
		run("recovery", runRecovery)
	case "pipeline":
		run("pipeline", runPipeline)
	case "recovery":
		run("recovery", runRecovery)
	default:
		fmt.Fprintf(os.Stderr, "未知场景 %q，可选 all | pipeline | recovery\n", *scenario)
		os.Exit(2)
	}

	if failures > 0 {
		os.Exit(1)
	}
}
