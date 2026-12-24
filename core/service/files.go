package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// Files in chat. Analogy: a message with a photo stapled to it. The message
// keeps a small label for each file (store.FileRef); the files themselves are
// kept in the database, so a backup has them too.
const (
	// MaxFileBytes is the largest file a message can carry. Files go
	// through the RPC API as base64 (api.MaxRPCBody is 16 MB).
	MaxFileBytes = 10 << 20
	// MaxFilesPerMessage limits how many files one message carries.
	MaxFilesPerMessage = 10
	// FilesFullMessages: only the newest messages with files send the files
	// themselves to the model; older ones only show their names (cost).
	FilesFullMessages = 3
	// fileTextChars: a text file is sent to the model cut to this.
	fileTextChars = 30000
)

// ErrFileType is returned for a file Gotong can't send to models.
var ErrFileType = errors.New("only images (PNG, JPEG, GIF, WebP), PDFs and text files can be sent")

// textTypes are the text files agents get as text, by extension.
var textTypes = map[string]string{
	".txt": "text/plain", ".md": "text/markdown", ".markdown": "text/markdown", ".csv": "text/csv",
	".tsv": "text/tab-separated-values", ".json": "application/json", ".log": "text/plain",
	".yaml": "text/yaml", ".yml": "text/yaml", ".xml": "text/xml", ".html": "text/html", ".htm": "text/html",
	".go": "text/plain", ".js": "text/plain", ".mjs": "text/plain", ".ts": "text/plain", ".py": "text/plain",
	".java": "text/plain", ".kt": "text/plain", ".swift": "text/plain", ".rs": "text/plain", ".c": "text/plain",
	".h": "text/plain", ".cpp": "text/plain", ".css": "text/plain", ".sh": "text/plain", ".sql": "text/plain",
	".toml": "text/plain", ".ini": "text/plain", ".env.example": "text/plain",
}

// fileType decides what kind of file data is (by its content, not the
// name a client sent): an image, a PDF or a text file.
func fileType(name string, data []byte) (string, error) {
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf":
		return t, nil
	}
	if utf8.Valid(data) && !strings.ContainsRune(string(data), 0) {
		if t, ok := textTypes[strings.ToLower(path.Ext(name))]; ok {
			return t, nil
		}
		return "text/plain", nil
	}
	return "", ErrFileType
}

// cleanFileName keeps only a short base name ("photo.png").
func cleanFileName(name string) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	name = path.Base(name)
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." || name == "/" {
		name = "file"
	}
	if utf8.RuneCountInString(name) > 120 {
		ext := path.Ext(name)
		if len(ext) > 12 {
			ext = ""
		}
		name = string([]rune(name)[:120-utf8.RuneCountInString(ext)]) + ext
	}
	return name
}

// UploadFile stores a file for a message you are about to send (dataBase64
// is the file in standard base64). Send it with SendFiles.
func (s *Service) UploadFile(name, dataBase64 string) (store.FileRef, error) {
	if len(dataBase64) > base64.StdEncoding.EncodedLen(MaxFileBytes)+4 {
		return store.FileRef{}, fmt.Errorf("the file is too big (at most %d MB)", MaxFileBytes>>20)
	}
	data, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return store.FileRef{}, errors.New("the file data is not valid base64")
	}
	if len(data) == 0 {
		return store.FileRef{}, errors.New("the file is empty")
	}
	if len(data) > MaxFileBytes {
		return store.FileRef{}, fmt.Errorf("the file is too big (at most %d MB)", MaxFileBytes>>20)
	}
	typ, err := fileType(name, data)
	if err != nil {
		return store.FileRef{}, err
	}
	f := store.File{
		FileRef:   store.FileRef{ID: s.newID("file"), Name: cleanFileName(name), Type: typ, Size: int64(len(data))},
		Data:      data,
		CreatedAt: time.Now(),
	}
	if err := s.st.AddFile(context.Background(), f); err != nil {
		return store.FileRef{}, err
	}
	s.cleanUnsentFiles()
	return f.FileRef, nil
}

// saveToolImages keeps the pictures a tool returned as files, so the tool's
// card can show them. A picture that isn't really an image is skipped.
func (s *Service) saveToolImages(tool string, images []tools.Image) []store.FileRef {
	var out []store.FileRef
	for i, im := range images {
		ext := strings.TrimPrefix(im.MIME, "image/")
		if ext == "jpeg" {
			ext = "jpg"
		}
		name := fmt.Sprintf("%s-%d.%s", shortToolName(tool), i+1, ext)
		typ, err := fileType(name, im.Data)
		if err != nil || !strings.HasPrefix(typ, "image/") || len(im.Data) > MaxFileBytes {
			continue
		}
		f := store.File{
			FileRef:   store.FileRef{ID: s.newID("file"), Name: name, Type: typ, Size: int64(len(im.Data))},
			Data:      im.Data,
			CreatedAt: time.Now(),
		}
		if err := s.st.AddFile(context.Background(), f); err != nil {
			log.Printf("keep a picture from %s: %v", tool, err)
			continue
		}
		out = append(out, f.FileRef)
	}
	return out
}

// shortToolName is "browser_take_screenshot" for "browser__browser_take_screenshot".
func shortToolName(tool string) string {
	if i := strings.LastIndex(tool, "__"); i >= 0 {
		tool = tool[i+2:]
	}
	if tool == "" {
		return "picture"
	}
	return tool
}

// UnsentFileAge: a file uploaded but not sent in a message for this long is
// removed (the paperclip was used, then the message was never sent).
const UnsentFileAge = 24 * time.Hour

// cleanUnsentFiles removes old files no message has, at most once an hour.
func (s *Service) cleanUnsentFiles() {
	s.mu.Lock()
	due := time.Since(s.filesCleaned) > time.Hour
	if due {
		s.filesCleaned = time.Now()
	}
	s.mu.Unlock()
	if due {
		_, _ = s.st.DeleteUnsentFiles(context.Background(), time.Now().Add(-UnsentFileAge))
	}
}

// GetFile returns a stored file with its data.
func (s *Service) GetFile(id string) (store.File, error) {
	return s.st.GetFile(context.Background(), id)
}

// SendFiles is Send with files (IDs from UploadFile). The text may be empty
// when there are files.
func (s *Service) SendFiles(channelID, threadRootID, text string, fileIDs []string) (SendResult, error) {
	refs, err := s.fileRefs(fileIDs)
	if err != nil {
		return SendResult{}, err
	}
	return s.sendMsg(channelID, threadRootID, text, refs, "user", "you", "", nil)
}

// fileRefs checks file IDs and returns their labels (each ID once).
func (s *Service) fileRefs(ids []string) ([]store.FileRef, error) {
	var out []store.FileRef
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		f, err := s.st.GetFile(context.Background(), id)
		if err != nil {
			return nil, fmt.Errorf("file %q: %w", id, err)
		}
		out = append(out, f.FileRef)
	}
	if len(out) > MaxFilesPerMessage {
		return nil, fmt.Errorf("at most %d files in one message", MaxFilesPerMessage)
	}
	return out, nil
}

// SetImageCheck tells the service which models can see images (the app
// knows from the model list). Without it, no model gets images.
func (s *Service) SetImageCheck(f func(model string) bool) {
	s.mu.Lock()
	s.imageCheck = f
	s.mu.Unlock()
}

// SetPDFReader sets how a PDF becomes text for a model that can't read
// PDFs itself (Settings → PDF reader, "A model"). Without it, or when it
// returns ok false, the PDF goes to OpenRouter as it is.
func (s *Service) SetPDFReader(f func(model string, file store.File) (string, bool)) {
	s.mu.Lock()
	s.pdfText = f
	s.mu.Unlock()
}

func (s *Service) seesImages(model string) bool {
	s.mu.Lock()
	f := s.imageCheck
	s.mu.Unlock()
	return f != nil && f(model)
}

// fileLabel is how a file shows in the text an agent reads.
func fileLabel(f store.FileRef) string {
	kind := "file"
	switch {
	case strings.HasPrefix(f.Type, "image/"):
		kind = "image"
	case f.Type == "application/pdf":
		kind = "PDF"
	case strings.HasPrefix(f.Type, "text/") || f.Type == "application/json":
		kind = "text file"
	}
	if f.ID == "" {
		return fmt.Sprintf("%s (%s, %s)", f.Name, kind, humanSize(f.Size))
	}
	return fmt.Sprintf("%s (%s, %s, id %s)", f.Name, kind, humanSize(f.Size), f.ID)
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// filesNote is the line added to a message's text that lists its files.
func filesNote(files []store.FileRef) string {
	if len(files) == 0 {
		return ""
	}
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = fileLabel(f)
	}
	return "[Attached: " + strings.Join(names, ", ") + "]"
}

// fileParts returns what the model gets for files: images (if model can see
// them), PDFs (the model itself when it reads PDFs, else OpenRouter's text reader; not local models) and text files as
// text. Files it can't get become a short note, so the agent doesn't guess.
func (s *Service) fileParts(model string) func(store.Message) []llm.ContentPart {
	images := s.seesImages(model)
	return func(m store.Message) []llm.ContentPart {
		var parts []llm.ContentPart
		for _, ref := range m.Files {
			parts = append(parts, s.filePart(ref, model, images))
		}
		return parts
	}
}

// filePart is one file as the model gets it (see fileParts).
func (s *Service) filePart(ref store.FileRef, model string, images bool) llm.ContentPart {
	local := llm.IsLocal(model)
	f, err := s.st.GetFile(context.Background(), ref.ID)
	if err != nil {
		return llm.ContentPart{Type: "text", Text: fmt.Sprintf("[%s: the file is gone]", ref.Name)}
	}
	dataURL := "data:" + f.Type + ";base64," + base64.StdEncoding.EncodeToString(f.Data)
	switch {
	case strings.HasPrefix(f.Type, "image/"):
		if images {
			return llm.ContentPart{Type: "image_url", ImageURL: &llm.ImageURL{URL: dataURL}}
		}
		return llm.ContentPart{Type: "text", Text: fmt.Sprintf(
			"[%s: your model can't see images. Say so, and suggest giving you a model that can.]", f.Name)}
	case f.Type == "application/pdf":
		if local {
			return llm.ContentPart{Type: "text", Text: fmt.Sprintf(
				"[%s: PDFs can't be read with a local model. Say so.]", f.Name)}
		}
		s.mu.Lock()
		read := s.pdfText
		s.mu.Unlock()
		if read != nil {
			if text, ok := read(model, f); ok {
				return llm.ContentPart{Type: "text", Text: text}
			}
		}
		return llm.ContentPart{Type: "file", File: &llm.FileData{Filename: f.Name, FileData: dataURL}}
	}
	text := string(f.Data)
	cut := ""
	if len(text) > fileTextChars {
		text = cutString(text, fileTextChars)
		cut = fmt.Sprintf("\n…(cut: the file has %s)", humanSize(f.Size))
	}
	return llm.ContentPart{Type: "text", Text: fmt.Sprintf("File %s:\n%s%s", f.Name, text, cut)}
}

// cutString shortens s to at most n bytes without splitting a character.
func cutString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
