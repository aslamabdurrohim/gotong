package app

import (
	"strings"
	"testing"
	"time"

	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/store"
)

func TestPDFReaderSetting(t *testing.T) {
	a, _, reqs := webTestApp(t)
	a.models, a.modelsAt = []ModelOption{{ID: "google/gem", PDFs: true}, {ID: "deepseek/x"}}, time.Now()

	if st := a.PDFReader(); st.Mode != PDFReaderFree || a.pdfEngine() != llm.FreePDFEngine {
		t.Fatalf("default = %+v, engine %s", st, a.pdfEngine())
	}
	for _, c := range []struct{ mode, model, want string }{
		{"model", "", "pick a model"},
		{"model", "deepseek/x", "can't read PDFs"},
		{"model", "local/llava", "local models"},
		{"maybe", "", "mode:"},
	} {
		if _, err := a.SetPDFReader(c.mode, c.model); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %q: err = %v, want %q", c.mode, c.model, err, c.want)
		}
	}
	if _, err := a.SetPDFReader("ocr", "ignored"); err != nil {
		t.Fatal(err)
	}
	if st := a.PDFReader(); st.Mode != "ocr" || st.Model != "" || a.pdfEngine() != llm.OCRPDFEngine {
		t.Errorf("ocr = %+v, engine %s", st, a.pdfEngine())
	}

	// "A model that reads PDFs": a model that can't read them gets the text,
	// read once and kept.
	if _, err := a.SetPDFReader("model", "google/gem"); err != nil {
		t.Fatal(err)
	}
	if s, _ := config.LoadSettings(a.dir); s.PDFReader != "model" || s.PDFReadModel != "google/gem" {
		t.Errorf("not saved: %+v", s)
	}
	f := store.File{FileRef: store.FileRef{ID: "f1", Name: "cv.pdf", Type: "application/pdf"}, Data: []byte("%PDF-1.4")}
	text, ok := a.pdfText("deepseek/x", f)
	if !ok || !strings.Contains(text, "cv.pdf") || !strings.Contains(text, "google/gem") || !strings.Contains(text, "The answer is 42.") {
		t.Fatalf("pdfText = %v %q", ok, text)
	}
	if len(*reqs) != 1 {
		t.Fatalf("requests = %d", len(*reqs))
	}
	r := (*reqs)[0]
	if r.Model != "google/gem" || len(r.Plugins) != 1 || r.Plugins[0].PDF.Engine != llm.NativePDFEngine ||
		len(r.Messages) != 2 || len(r.Messages[1].Parts) != 1 || r.Messages[1].Parts[0].File == nil {
		t.Errorf("reader request = %+v", r)
	}
	if _, ok := a.pdfText("deepseek/x", f); !ok || len(*reqs) != 1 {
		t.Errorf("read again instead of the kept text: %d requests", len(*reqs))
	}
	// A model that reads PDFs itself still gets the file as it is.
	if _, ok := a.pdfText("google/gem", f); ok {
		t.Error("a model that reads PDFs got text")
	}
	// Free reader again: no text from Gotong.
	if _, err := a.SetPDFReader("", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.pdfText("deepseek/x", f); ok {
		t.Error("free reader: Gotong made text")
	}
}
