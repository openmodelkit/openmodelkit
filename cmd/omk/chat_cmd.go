package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/openmodelkit/openmodelkit/internal/bench"
	"github.com/openmodelkit/openmodelkit/internal/chat"
	"github.com/openmodelkit/openmodelkit/internal/engine"
	"github.com/openmodelkit/openmodelkit/internal/manifest"
	"github.com/openmodelkit/openmodelkit/internal/ui"
)

// chatLoop is the conversation omk run opens in the terminal, with the kit's recipe. It ends on
// Ctrl-D, /bye or Ctrl-C, and the engine stops with it.
func chatLoop(ctx context.Context, u *ui.UI, run *engine.Running, kit *manifest.Kit, hideThinking bool) error {
	s := &chat.Session{API: run.API, Model: kit.Manifest.Engine.Launch.Model, Request: bench.RequestFields(kit.Manifest, "")}
	also := ""
	if run.UI != "" {
		also = "Also in your browser: " + run.UI + " · "
	}
	u.Println("%s", u.Dim(also+"Ctrl-D to quit, /clear to start over."))
	u.Println("")

	lines := make(chan string)
	go func() {
		r := bufio.NewReader(os.Stdin)
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				close(lines)
				return
			}
			lines <- strings.TrimSpace(line)
		}
	}()

	for {
		fmt.Fprint(os.Stdout, u.Bold(">>> "))
		var line string
		var open bool
		select {
		case <-ctx.Done():
			fmt.Fprintln(os.Stdout)
			return nil
		case <-run.Exited():
			return failf("engine_stopped", "the engine stopped on its own (%v); its log: %s", run.Group.Err(), run.LogPath)
		case line, open = <-lines:
		}
		switch {
		case !open:
			fmt.Fprintln(os.Stdout)
			return nil
		case line == "":
			continue
		case line == "/bye" || line == "/exit" || line == "/quit":
			return nil
		case line == "/clear":
			s.Clear()
			continue
		}
		fmt.Fprintln(os.Stdout)
		if err := s.Send(ctx, line, os.Stdout, chat.Styles{Thinking: u.Dim, Hide: hideThinking}); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			u.Warn("%v", err)
		}
		fmt.Fprintln(os.Stdout)
	}
}
