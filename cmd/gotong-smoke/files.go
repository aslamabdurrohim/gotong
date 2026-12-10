package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"

	"github.com/aslamabdurrohim/gotong/core/service"
)

// redSquare is a 64x64 PNG of one red square on white.
func redSquare() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := color.RGBA{255, 255, 255, 255}
			if x >= 12 && x < 52 && y >= 12 && y < 52 {
				c = color.RGBA{220, 20, 20, 255}
			}
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// textPDF is a one-page PDF with one line of text.
func textPDF(line string) []byte {
	stream := fmt.Sprintf("BT /F1 18 Tf 72 720 Td (%s) Tj ET", line)
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// filesCheck sends a picture and a PDF to @assistant (the default model can
// see images; OpenRouter reads the PDF) and checks the answer uses both.
func filesCheck(svc *service.Service, rec *recorder) error {
	img, err := svc.UploadFile("square.png", base64.StdEncoding.EncodeToString(redSquare()))
	if err != nil {
		return fmt.Errorf("upload image: %w", err)
	}
	pdf, err := svc.UploadFile("note.pdf", base64.StdEncoding.EncodeToString(textPDF("The code word is pineapple.")))
	if err != nil {
		return fmt.Errorf("upload pdf: %w", err)
	}
	if img.Type != "image/png" || pdf.Type != "application/pdf" {
		return fmt.Errorf("types: %s, %s", img.Type, pdf.Type)
	}
	m := rec.mark()
	if _, err := svc.SendFiles(service.MainChannelID, "", "@assistant Two questions, no tools needed: "+
		"what colour is the square in the picture, and what is the code word in the PDF? Answer in one short line.",
		[]string{img.ID, pdf.ID}); err != nil {
		return err
	}
	evs, err := rec.waitRunEnds(m, 1)
	if err != nil {
		return err
	}
	if err := failedRuns(evs); err != nil {
		return err
	}
	end := runEnds(evs)[0]
	if end.Message == nil {
		return fmt.Errorf("no reply")
	}
	text := strings.ToLower(end.Message.Text)
	fmt.Printf("      reply: %q\n", end.Message.Text)
	if !strings.Contains(text, "red") {
		return fmt.Errorf("the reply doesn't name the colour (red)")
	}
	if !strings.Contains(text, "pineapple") {
		return fmt.Errorf("the reply doesn't have the code word from the PDF (pineapple)")
	}
	return nil
}
