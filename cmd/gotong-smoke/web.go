package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/app"
	"github.com/aslamabdurrohim/gotong/core/config"
)

// webScenarios check web_search and read_page with a real model. Search
// goes to a fake Tavily on this machine (no key or credits needed, and the
// keychain is not touched); pages are real public pages.
func webScenarios(a *app.App, rec *recorder, mainCh string) {
	svc := a.Service
	tavily := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tvly-smoke" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"results":[{"title":"Example Domain","url":"https://example.com/",`+
			`"content":"This domain is for use in documentation examples."}]}`)
	}))
	defer tavily.Close()
	os.Setenv("TAVILY_API_KEY", "tvly-smoke")
	os.Setenv("GOTONG_TAVILY_URL", tavily.URL)
	a.ReloadWebSearch()
	defer func() {
		os.Unsetenv("TAVILY_API_KEY")
		os.Unsetenv("GOTONG_TAVILY_URL")
		a.ReloadWebSearch()
	}()

	_, err := svc.SaveAgent(agent.Agent{Handle: "researcher", Model: config.DefaultModel(), UseTools: true,
		SystemPrompt: "You research on the web. Use web_search to find pages and read_page to read them. Answer briefly."}, true)
	if err != nil {
		check("web: researcher agent", err)
		return
	}

	check("web: an agent searches (web_search) and reads the result (read_page)", func() error {
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@researcher search the web for the IANA example domain, read the top result with read_page, and tell me the exact title of that page."); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		reply := runEnds(evs)[0].Message.Text
		if !usedTool(evs, "builtin__web_search") || !usedTool(evs, "builtin__read_page") || !strings.Contains(reply, "Example Domain") {
			return fmt.Errorf("search=%v read=%v reply=%q", usedTool(evs, "builtin__web_search"), usedTool(evs, "builtin__read_page"), reply)
		}
		return nil
	}())

	check("web: a long page is read by the reading model (Wikipedia)", func() error {
		m := rec.mark()
		if _, err := svc.Send(mainCh, "", "@researcher use read_page on https://en.wikipedia.org/wiki/Go_(programming_language) and tell me which company designed the Go language."); err != nil {
			return err
		}
		evs, err := rec.waitRunEnds(m, 1)
		if err != nil {
			return err
		}
		if err := failedRuns(evs); err != nil {
			return err
		}
		reply := runEnds(evs)[0].Message.Text
		if !usedTool(evs, "builtin__read_page") || !strings.Contains(reply, "Google") {
			return fmt.Errorf("read=%v reply=%q", usedTool(evs, "builtin__read_page"), reply)
		}
		return nil
	}())
}
