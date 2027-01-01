// gotong-server runs the Gotong core without a window, so agents, routines
// and the webhook keep working on an always-on machine (a VPS, a mini PC or
// a desktop). The desktop app, the web app and phones connect to it.
//
//	gotong-server set-key                      # once: paste the OpenRouter key
//	gotong-server token add macbook            # once per device; prints its token
//	gotong-server                              # serve on 127.0.0.1:8787
//	gotong-server -addr 100.101.102.103:8787   # serve on the Tailscale address
//
// Data lives in GOTONG_HOME (default: the OS config folder + /gotong).
// Routines use the machine's time zone; set TZ=Asia/Jakarta on a UTC server.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/api"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/secrets"
)

// Version is set at build time with -ldflags "-X main.Version=...".
var Version = "dev"

// DefaultAddr only accepts connections from this machine.
const DefaultAddr = "127.0.0.1:8787"

const usage = `gotong-server: the Gotong core as an always-on server

Usage:
  gotong-server [-addr host:port]       serve (default ` + DefaultAddr + `)
  gotong-server setup [-print]          open the setup page (keys, pairing, devices) on this computer
  gotong-server pair [device]           make a one-time pairing code for a new device (10 minutes)
  gotong-server set-key                 save the OpenRouter key (read from stdin)
  gotong-server set-local-models <url>  use local models (Ollama, LM Studio) at this address;
                                        works without an OpenRouter key
  gotong-server set-tavily-key          save the Tavily key for web search (read from stdin;
                                        an empty line removes it)
  gotong-server token add <device>      add a device and print its token (shown once)
  gotong-server token list              list devices
  gotong-server token revoke <device>   remove a device; its token stops working
  gotong-server reset-login [-off]      the owner's new password (read from stdin), 2FA off;
                                        -off turns sign-in off (paired devices only)
  gotong-server backup [-dir d] [-keep n]  copy the database now (also done daily while serving)
  gotong-server export [-o file]         one backup file to move this server to another machine
                                        (chats, agents, skills, knowledge, routines, MCP servers,
                                        settings; not the keys or paired devices)
  gotong-server restore [-force] <file>  load such a file into this server (stop it first)
  gotong-server info                    show the data folder, time zone and devices
  gotong-server doctor [-fix] [-undo]   check the data folder, settings, database, disk and
                                        backups; -fix asks before each repair and backs up
                                        first; -undo puts back the last repair
  gotong-server gotools <folder>        MCP server (stdio) with go build/test/vet, go mod tidy
                                        and gofmt for one project folder; add it in Tools
  gotong-server version

Every command also takes -data <folder> (same as GOTONG_HOME).
Environment: GOTONG_HOME (data folder), TZ (time zone for routines),
GOTONG_MODEL (default model), OPENROUTER_API_KEY (overrides set-key),
TAVILY_API_KEY (overrides set-tavily-key).
`

func main() {
	log.SetFlags(log.LstdFlags)
	os.Args = takeDataFlag(os.Args)
	// gotools is an MCP server the agents use on a project folder. It needs
	// no data folder, and it runs without GOTONG_HOME (childenv), so it must
	// not make the default one.
	if len(os.Args) > 1 && os.Args[1] == "gotools" {
		goToolsCmd(os.Args[2:])
		return
	}
	dir, err := config.Dir()
	if err != nil {
		fatal(err)
	}
	// The server keeps secrets in a file, never in the OS keychain.
	app.Keychain = &secrets.File{Path: filepath.Join(dir, "secrets.json")}
	tokens := &api.Tokens{Path: filepath.Join(dir, "devices.json")}

	args := os.Args[1:]
	cmd := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "", "serve":
		serve(dir, tokens, args)
	case "set-key":
		setKey()
	case "set-tavily-key":
		setTavilyKey()
	case "set-local-models":
		setLocalModels(dir, args)
	case "setup":
		setupCmd(dir, args)
	case "pair":
		pairCmd(dir, args)
	case "token":
		token(tokens, args)
	case "reset-login":
		resetLoginCmd(dir, tokens, args)
	case "backup":
		backupCmd(dir, args)
	case "export":
		exportCmd(dir, args)
	case "restore":
		restoreCmd(dir, args)
	case "info":
		info(dir, tokens)
	case "doctor":
		doctorCmd(dir, args)
	case "version":
		fmt.Println(Version)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
}

// takeDataFlag handles "-data <folder>" anywhere on the command line by
// setting GOTONG_HOME, and removes it from the arguments.
func takeDataFlag(argv []string) []string {
	out := argv[:1]
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case (a == "-data" || a == "--data") && i+1 < len(argv):
			os.Setenv("GOTONG_HOME", argv[i+1])
			i++
		case strings.HasPrefix(a, "-data=") || strings.HasPrefix(a, "--data="):
			os.Setenv("GOTONG_HOME", a[strings.Index(a, "=")+1:])
		default:
			out = append(out, a)
		}
	}
	return out
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
