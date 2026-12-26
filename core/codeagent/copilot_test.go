package codeagent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const copilotOK = `echo changed > made.txt
echo '{"type":"assistant.message","data":{"messageId":"m1","content":"Looking at the files.","toolRequests":[{"toolCallId":"t1","name":"view"}]}}'
echo '{"type":"tool.execution_start","data":{"toolCallId":"t1","toolName":"view","arguments":{}}}'
echo '{"type":"tool.execution_complete","data":{"toolCallId":"t1","success":true,"result":{"content":"ok"}}}'
echo '{"type":"tool.execution_complete","data":{"toolCallId":"t2","success":true,"result":{"content":"ok"}}}'
echo '{"type":"assistant.message","data":{"messageId":"m2","content":[{"text":"Added "},"made.txt."],"toolRequests":[]}}'
echo '{"type":"result","exitCode":0,"usage":{"totalApiDurationMs":12,"sessionDurationMs":34}}'`

func TestCopilotRunJob(t *testing.T) {
	t.Setenv("COPILOT_HOME", t.TempDir())
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN", "COPILOT_GITHUB_TOKEN", "OPENROUTER_API_KEY"} {
		t.Setenv(k, "should-not-pass")
	}
	prog, out := fakeCodex(t, copilotOK) // the same kind of fake: saves args, env, stdin
	task := t.TempDir()

	r, err := Copilot.Run(context.Background(), Settings{Enabled: true, Command: prog, Model: "auto"}, task, "-add a file")
	if err != nil {
		t.Fatal(err)
	}
	if r.Answer != "Added made.txt." || r.Turns != 2 || r.Failed {
		t.Errorf("result = %+v", r)
	}
	if got := read(t, filepath.Join(out, "stdin")); got != "-add a file" {
		t.Errorf("stdin = %q (the job goes in on stdin)", got)
	}
	args := read(t, filepath.Join(out, "args"))
	for _, want := range []string{
		"--output-format\njson\n",
		"--available-tools=view,create,edit,grep,glob\n",
		"--allow-tool=write\n", "--deny-tool=url\n", "--deny-tool=memory\n", "--deny-tool=shell\n",
		"--disable-builtin-mcps\n", "--disallow-temp-dir\n", "--no-ask-user\n",
		"--model\nauto\n",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args lack %q:\n%s", want, args)
		}
	}
	for _, never := range []string{"--allow-all", "--yolo", "--allow-all-paths", "--allow-all-urls", "--trust-folder", "bash", "--allow-tool=shell", "web_fetch"} {
		if strings.Contains(args, never) {
			t.Errorf("args have %q:\n%s", never, args)
		}
	}
	env := read(t, filepath.Join(out, "env"))
	for _, k := range []string{"GH_TOKEN=", "GITHUB_TOKEN=", "COPILOT_GITHUB_TOKEN=", "OPENROUTER_API_KEY="} {
		if strings.Contains(env, "\n"+k) || strings.HasPrefix(env, k) {
			t.Errorf("environment has %s", k)
		}
	}

	// With commands allowed: the shell tools, in Copilot's OS sandbox.
	if _, err := Copilot.Run(context.Background(), Settings{Enabled: true, Command: prog, AllowShell: true}, task, "job"); err != nil {
		t.Fatal(err)
	}
	args = read(t, filepath.Join(out, "args"))
	for _, want := range []string{"--available-tools=view,create,edit,grep,glob,bash,read_bash,write_bash,stop_bash,list_bash\n", "--allow-tool=shell\n", "--sandbox\n", "--deny-tool=url\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("shell args lack %q:\n%s", want, args)
		}
	}
	if strings.Contains(args, "--deny-tool=shell") {
		t.Errorf("shell denied while allowed:\n%s", args)
	}
}

func TestCopilotRefusesTrustedFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COPILOT_HOME", home)
	prog, out := fakeCodex(t, copilotOK)
	data := t.TempDir()
	task := filepath.Join(data, "worktrees", "t1")
	os.MkdirAll(task, 0o755)
	os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"trustedFolders":["/elsewhere",`+tomlString(data)+`]}`), 0o600)
	_, err := Copilot.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job")
	if err == nil || !strings.Contains(err.Error(), "trusts the folder") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "args")); err == nil {
		t.Error("Copilot ran for a trusted folder")
	}
	os.WriteFile(filepath.Join(home, "config.json"), []byte(`{"trustedFolders":["/elsewhere"]}`), 0o600)
	if _, err := Copilot.Run(context.Background(), Settings{Enabled: true, Command: prog}, task, "job"); err != nil {
		t.Fatalf("other folder trusted: %v", err)
	}
}

// A sign-in problem: Copilot prints only a result line with exit code 1,
// and the reason on stderr; that reason reaches the agent.
func TestCopilotSignInError(t *testing.T) {
	t.Setenv("COPILOT_HOME", t.TempDir())
	prog, _ := fakeCodex(t, `echo '{"type":"result","exitCode":1,"usage":{}}'
echo "Error: No authentication information found." >&2
exit 1`)
	_, err := Copilot.Run(context.Background(), Settings{Enabled: true, Command: prog}, t.TempDir(), "job")
	if err == nil || !strings.Contains(err.Error(), "Copilot CLI failed") || !strings.Contains(err.Error(), "No authentication") {
		t.Errorf("err = %v", err)
	}
	if _, ok := ProviderByID("copilot"); !ok || Copilot.ToolName() != "copilot" {
		t.Error("copilot is not a provider")
	}
}

func TestParseCopilot(t *testing.T) {
	r, err := parseCopilot([]byte(`{"type":"assistant.message","data":{"content":"Half done."}}
{"type":"result","exitCode":2}
`))
	if err != nil || !r.Failed || r.Answer != "Half done." {
		t.Errorf("failed run: %+v %v", r, err)
	}
	if _, err := parseCopilot([]byte("Error: not JSON")); err == nil {
		t.Error("plain text parsed")
	}
}
