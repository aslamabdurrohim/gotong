package service

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

// A 1x1 PNG.
var pngData, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")

func b64(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func TestUploadFileTypes(t *testing.T) {
	svc, _ := newSvc(t)
	cases := []struct {
		name string
		data []byte
		typ  string
	}{
		{"photo.png", pngData, "image/png"},
		{"../../etc/passwd.png", pngData, "image/png"}, // the name is cleaned, the type comes from the data
		{"report.pdf", []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n"), "application/pdf"},
		{"notes.md", []byte("# Notes\nhello"), "text/markdown"},
		{"data.csv", []byte("a,b\n1,2\n"), "text/csv"},
		{"unknown.xyz", []byte("plain words"), "text/plain"},
		{"fake.png", []byte("not really a png"), "text/plain"},
	}
	for _, c := range cases {
		ref, err := svc.UploadFile(c.name, b64(c.data))
		if err != nil || ref.Type != c.typ || ref.Size != int64(len(c.data)) || ref.ID == "" {
			t.Errorf("%s: ref=%+v err=%v", c.name, ref, err)
		}
		if strings.Contains(ref.Name, "/") {
			t.Errorf("%s: name not cleaned: %q", c.name, ref.Name)
		}
	}
	for name, data := range map[string]string{
		"binary": b64([]byte{0x7f, 'E', 'L', 'F', 0, 1, 2}), "empty": "", "not base64": "%%%",
		"too big": b64(make([]byte, MaxFileBytes+1)),
	} {
		if _, err := svc.UploadFile("x.bin", data); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	ref, _ := svc.UploadFile("photo.png", b64(pngData))
	f, err := svc.GetFile(ref.ID)
	if err != nil || string(f.Data) != string(pngData) {
		t.Errorf("GetFile: %v", err)
	}
	if _, err := svc.GetFile("file_missing"); err == nil {
		t.Error("missing file found")
	}
}

func TestSendFilesAndWhatAgentsGet(t *testing.T) {
	svc, rec := newSvc(t)
	img, _ := svc.UploadFile("photo.png", b64(pngData))
	txt, _ := svc.UploadFile("notes.md", b64([]byte("the secret word is mango")))
	pdf, _ := svc.UploadFile("report.pdf", b64([]byte("%PDF-1.4\nx")))

	if _, err := svc.SendFiles(MainChannelID, "", "", nil); err == nil {
		t.Error("empty message without files accepted")
	}
	if _, err := svc.SendFiles(MainChannelID, "", "hi", []string{"file_missing"}); err == nil {
		t.Error("unknown file accepted")
	}
	res, err := svc.SendFiles(MainChannelID, "", "", []string{img.ID, txt.ID, pdf.ID, img.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Message.Files) != 3 || res.Message.Text != "" {
		t.Fatalf("message = %+v", res.Message)
	}
	wait(t, rec) // the default agent answered
	h, _ := svc.History(MainChannelID)
	if len(h[0].Files) != 3 || h[0].Files[1].Name != "notes.md" {
		t.Fatalf("history files = %+v", h[0].Files)
	}

	a := agent.Agent{Handle: "assistant", Model: "vision/model"}
	parts := func(model string, see bool) []llm.ContentPart {
		svc.SetImageCheck(func(m string) bool { return see && m == model })
		msgs := buildContext(a, nil, false, nil, h[:1], store.Summary{}, svc.fileParts(model), nil)
		last := msgs[len(msgs)-1]
		if !strings.Contains(last.Content, "[Attached: photo.png (image, 70 bytes, id "+img.ID+"), notes.md (text file, 24 bytes, id "+txt.ID+"), report.pdf (PDF, 10 bytes, id "+pdf.ID+")]") {
			t.Errorf("file names not in the text: %q", last.Content)
		}
		return last.Parts
	}
	p := parts("vision/model", true)
	if len(p) != 3 || p[0].Type != "image_url" || !strings.HasPrefix(p[0].ImageURL.URL, "data:image/png;base64,") ||
		p[1].Type != "text" || !strings.Contains(p[1].Text, "mango") ||
		p[2].Type != "file" || p[2].File.Filename != "report.pdf" || !strings.HasPrefix(p[2].File.FileData, "data:application/pdf;base64,") {
		t.Errorf("vision model parts = %+v", p)
	}
	p = parts("text/model", false)
	if p[0].Type != "text" || !strings.Contains(p[0].Text, "can't see images") {
		t.Errorf("text model gets a note for the image: %+v", p[0])
	}
	p = parts("local/qwen3", false)
	if p[2].Type != "text" || !strings.Contains(p[2].Text, "local model") {
		t.Errorf("local model gets a note for the PDF: %+v", p[2])
	}
	// Settings → PDF reader → a model: the hook gives the PDF's text.
	svc.SetPDFReader(func(model string, f store.File) (string, bool) {
		return "File " + f.Name + " as text: hello", model == "text/model"
	})
	p = parts("text/model", false)
	if p[2].Type != "text" || p[2].Text != "File report.pdf as text: hello" {
		t.Errorf("PDF reader text: %+v", p[2])
	}
	if p = parts("vision/model", true); p[2].Type != "file" {
		t.Errorf("hook said no: the PDF goes as it is: %+v", p[2])
	}
}

func TestOnlyNewestFilesAreSent(t *testing.T) {
	svc, _ := newSvc(t)
	svc.SetImageCheck(func(string) bool { return true })
	img, _ := svc.UploadFile("photo.png", b64(pngData))
	var history []Message
	for i := 0; i < FilesFullMessages+2; i++ {
		history = append(history, Message{ID: "m" + string(rune('a'+i)), AuthorType: "user", Author: "you", Text: "look", Files: []store.FileRef{img}})
	}
	msgs := buildContext(agent.Agent{Handle: "assistant"}, nil, false, nil, history, store.Summary{}, svc.fileParts("m"), nil)
	withParts := 0
	for _, m := range msgs {
		if len(m.Parts) > 0 {
			withParts++
		}
		if m.Role == llm.RoleUser && !strings.Contains(m.Content, "[Attached: photo.png") {
			t.Errorf("file name missing: %q", m.Content)
		}
	}
	if withParts != FilesFullMessages || len(msgs[len(msgs)-1].Parts) == 0 || len(msgs[1].Parts) != 0 {
		t.Errorf("messages with files sent = %d", withParts)
	}
}

func TestCleanFileName(t *testing.T) {
	for in, want := range map[string]string{
		"a/b/c.png": "c.png", `C:\Users\x\photo.jpg`: "photo.jpg", "": "file", "..": "file", "new\nline.txt": "newline.txt",
	} {
		if got := cleanFileName(in); got != want {
			t.Errorf("cleanFileName(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("é", 300) + ".pdf"
	if got := cleanFileName(long); !strings.HasSuffix(got, ".pdf") || len([]rune(got)) != 120 {
		t.Errorf("long name: %d runes %q", len([]rune(got)), got[len(got)-8:])
	}
}

func TestUnsentFilesAreRemoved(t *testing.T) {
	svc, rec := newSvc(t)
	old := time.Now().Add(-UnsentFileAge - time.Hour)
	ctx := context.Background()
	unsent := store.File{FileRef: store.FileRef{ID: "file_old", Name: "a.png", Type: "image/png", Size: 1}, Data: []byte{1}, CreatedAt: old}
	sent := store.File{FileRef: store.FileRef{ID: "file_sent", Name: "b.png", Type: "image/png", Size: 1}, Data: []byte{1}, CreatedAt: old}
	svc.st.AddFile(ctx, unsent)
	svc.st.AddFile(ctx, sent)
	if _, err := svc.SendFiles(MainChannelID, "", "here", []string{"file_sent"}); err != nil {
		t.Fatal(err)
	}
	wait(t, rec)
	if _, err := svc.UploadFile("new.txt", b64([]byte("new"))); err != nil { // cleans up, at most once an hour
		t.Fatal(err)
	}
	if _, err := svc.GetFile("file_old"); err == nil {
		t.Error("an old unsent file is still there")
	}
	if _, err := svc.GetFile("file_sent"); err != nil {
		t.Errorf("a sent file was removed: %v", err)
	}
}
