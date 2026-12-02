// gotong-cli is a terminal client for the Gotong core. Use it to test
// OpenRouter, agents and MCP tools without the desktop UI.
//
//	export OPENROUTER_API_KEY=sk-or-...
//	go run ./cmd/gotong-cli             # chat
//	go run ./cmd/gotong-cli -models gpt # list tool-capable models matching "gpt"
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"

	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
)

func main() {
	models := flag.String("models", "", "list tool-capable OpenRouter models whose ID contains this text (use \"all\" for every model) and exit")
	flag.Parse()

	if *models != "" {
		listModels(*models)
		return
	}

	ui := &terminal{ends: make(chan service.RunEnd, 8)}
	a, err := app.Start(context.Background(), ui)
	if err != nil {
		fatal(err)
	}
	defer a.Close()

	fmt.Printf("Config folder: %s\n", a.Info.ConfigDir)
	fmt.Printf("Tools: %s\n", strings.Join(a.Info.Tools, ", "))
	for name, e := range a.Info.MCPErrors {
		fmt.Printf("  ! MCP %s: %s\n", name, e)
	}
	var handles []string
	for _, ag := range a.Service.Agents() {
		handles = append(handles, fmt.Sprintf("@%s (%s)", ag.Handle, ag.Model))
	}
	fmt.Printf("Agents: %s\n", strings.Join(handles, ", "))
	fmt.Println("Type a message. Use @handle to pick agents. Ctrl+C stops a running agent; /quit exits.")

	// Ctrl+C cancels the running agent instead of killing the program.
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	go func() {
		for range sigs {
			if id := ui.activeRun(); id != "" {
				a.Service.Cancel(id)
			} else {
				fmt.Println("\nbye")
				os.Exit(0)
			}
		}
	}()

	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\nyou> ")
		if !in.Scan() {
			return
		}
		line := strings.TrimSpace(in.Text())
		switch line {
		case "":
			continue
		case "/quit", "/exit":
			return
		}
		res, err := a.Service.Send(service.MainChannelID, "", line)
		if err != nil {
			fmt.Println("error:", err)
			continue
		}
		for range res.Agents { // wait until every agent answered
			<-ui.ends
		}
	}
}

// terminal prints service events.
type terminal struct {
	mu     sync.Mutex
	active string
	ends   chan service.RunEnd
}

func (t *terminal) activeRun() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.active
}

func (t *terminal) Emit(event string, data any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ev := data.(type) {
	case service.RunStart:
		t.active = ev.RunID
		fmt.Printf("\n@%s> ", ev.Agent)
	case service.RunDelta:
		fmt.Print(ev.Text)
	case service.RunTool:
		if ev.Phase == "start" {
			fmt.Printf("\n  [tool] %s %s", ev.Tool, ev.Args)
		} else {
			mark := "ok"
			if ev.IsError {
				mark = "error"
			}
			fmt.Printf("\n  [tool %s] %s\n", mark, oneLine(ev.Result, 200))
		}
	case service.RunEnd:
		t.active = ""
		if ev.Status != "done" {
			fmt.Printf("\n  [%s] %s", ev.Status, ev.Error)
		}
		fmt.Printf("\n  (%d steps, %d tokens, $%.5f)\n", ev.Steps, ev.Usage.TotalTokens, ev.Usage.Cost)
		t.ends <- ev
	}
}

func listModels(filter string) {
	c := &llm.Client{APIKey: os.Getenv("OPENROUTER_API_KEY"), AppTitle: "Gotong"}
	ms, err := c.ListModels(context.Background(), true)
	if err != nil {
		fatal(err)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	for _, m := range ms {
		if filter == "all" || strings.Contains(strings.ToLower(m.ID), strings.ToLower(filter)) {
			fmt.Printf("%-50s ctx=%-8d in=$%s/tok out=$%s/tok\n", m.ID, m.ContextLength, m.Pricing.Prompt, m.Pricing.Completion)
		}
	}
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
