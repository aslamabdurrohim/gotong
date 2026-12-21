package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
)

func setKey() {
	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Print("Paste your OpenRouter key and press Enter: ")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fatal(err)
	}
	if err := app.SaveAPIKey(strings.TrimSpace(line)); err != nil {
		fatal(err)
	}
	fmt.Println("Saved. Restart gotong-server if it is running.")
}

// setLocalModels saves the local model server address (Ollama, LM Studio).
// With it, the server starts its agents even without an OpenRouter key.
func setLocalModels(dir string, args []string) {
	if len(args) != 1 {
		fatal(errors.New("usage: gotong-server set-local-models <address, e.g. http://127.0.0.1:11434/v1, or \"\" for off>"))
	}
	raw, err := app.SaveLocalURL(dir, args[0])
	if err != nil {
		fatal(err)
	}
	if raw == "" {
		fmt.Println("Local models turned off. Restart gotong-server if it is running.")
		return
	}
	fmt.Println("Saved " + raw + ". Restart gotong-server if it is running (or set it on the setup page, which needs no restart).")
}

// setTavilyKey saves the web search key. The server reads it at start.
func setTavilyKey() {
	if fi, _ := os.Stdin.Stat(); fi != nil && fi.Mode()&os.ModeCharDevice != 0 {
		fmt.Print("Paste your Tavily key (tvly-…) and press Enter, or just Enter to remove it: ")
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		fatal(err)
	}
	key := strings.TrimSpace(line)
	if key == "" {
		if err := app.Keychain.Delete(config.TavilyKeySecret); err != nil {
			fatal(err)
		}
		fmt.Println("Removed. Restart gotong-server if it is running.")
		return
	}
	if strings.ContainsAny(key, " \t") {
		fatal(errors.New("the key should be one word, like tvly-…"))
	}
	if err := app.Keychain.Set(config.TavilyKeySecret, key); err != nil {
		fatal(err)
	}
	fmt.Println("Saved. Restart gotong-server if it is running; agents then get web_search.")
}

func token(tokens *api.Tokens, args []string) {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch {
	case args[0] == "add" && len(args) == 2:
		t, err := tokens.Add(args[1])
		if err != nil {
			fatal(err)
		}
		fmt.Printf("Device %q added. Its token (shown only once):\n\n  %s\n\nFor a script: send it as \"Authorization: Bearer <token>\" (see docs/webhook.md).\nApps connect with a pairing code instead: gotong-server pair.\n", args[1], t)
	case args[0] == "list":
		ds, err := tokens.List()
		if err != nil {
			fatal(err)
		}
		if len(ds) == 0 {
			fmt.Println("No devices.")
		}
		for _, d := range ds {
			fmt.Printf("%-20s added %s\n", d.Name, d.CreatedAt.Local().Format("2006-01-02 15:04"))
		}
	case args[0] == "revoke" && len(args) == 2:
		if err := tokens.Revoke(args[1]); err != nil {
			fatal(err)
		}
		fmt.Printf("Device %q removed.\n", args[1])
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

func info(dir string, tokens *api.Tokens) {
	zone, _ := time.Now().Zone()
	fmt.Printf("data folder: %s\ntime zone:   %s (%s), now %s\n", dir, time.Local, zone, time.Now().Format("2006-01-02 15:04"))
	if _, err := os.Stat(config.DBPath(dir)); err == nil {
		fmt.Println("database:    yes")
	} else {
		fmt.Println("database:    not yet (created on first start, or use import)")
	}
	if _, err := config.LoadAPIKey(dir, app.Keychain); err == nil {
		fmt.Println("api key:     set")
	} else {
		fmt.Println("api key:     missing (run set-key)")
	}
	if k, err := app.Keychain.Get(config.TavilyKeySecret); (err == nil && strings.TrimSpace(k) != "") || os.Getenv("TAVILY_API_KEY") != "" {
		fmt.Println("web search:  on (Tavily key set)")
	} else {
		fmt.Println("web search:  off (run set-tavily-key to turn it on)")
	}
	ds, _ := tokens.List()
	fmt.Printf("devices:     %d\n", len(ds))
}
