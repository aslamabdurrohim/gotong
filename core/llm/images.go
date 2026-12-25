package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Pictures with OpenRouter's Image API (POST /images): the make_picture
// tool, with the model from Settings → Pictures.

// MaxPicturePrompt is the longest picture description sent.
const MaxPicturePrompt = 4000

// maxPictureResponse caps what OpenRouter sends back (base64 pictures).
const maxPictureResponse = 40 << 20

// PictureAspects are the shapes Gotong offers (providers clamp to theirs).
var PictureAspects = map[string]bool{"": true, "1:1": true, "16:9": true, "9:16": true, "3:2": true, "2:3": true, "4:3": true, "3:4": true, "4:5": true}

// PictureRequest is one picture to make.
type PictureRequest struct {
	Model  string
	Prompt string
	Aspect string // "" = the model's default
	// References are pictures to start from or to change, as data URLs
	// (data:image/png;base64,…).
	References []string
}

// Picture is one picture a model made.
type Picture struct {
	MIME string
	Data []byte
}

// ListPictureModels lists OpenRouter's models that make pictures.
func (c *Client) ListPictureModels(ctx context.Context) ([]Model, error) {
	return c.listModels(ctx, c.openRouter(), "/models?output_modalities=image")
}

// MakePicture asks an image model for one picture. The usage carries the
// cost OpenRouter reports.
func (c *Client) MakePicture(ctx context.Context, r PictureRequest) ([]Picture, Usage, error) {
	r.Prompt = strings.TrimSpace(r.Prompt)
	switch {
	case c.apiKey() == "":
		return nil, Usage{}, errors.New("pictures need an OpenRouter key on the server")
	case strings.TrimSpace(r.Model) == "":
		return nil, Usage{}, errors.New("no picture model is set (Settings → Pictures)")
	case r.Prompt == "":
		return nil, Usage{}, errors.New("describe the picture to make")
	case !PictureAspects[r.Aspect]:
		return nil, Usage{}, fmt.Errorf("aspect_ratio %q: use 1:1, 16:9, 9:16, 3:2, 2:3, 4:3, 3:4 or 4:5", r.Aspect)
	case len(r.References) > 4:
		return nil, Usage{}, errors.New("at most 4 pictures to start from")
	}
	if _, _, local := SplitLocal(r.Model); local {
		return nil, Usage{}, errors.New("pictures use an OpenRouter image model, not a local one")
	}
	if p := []rune(r.Prompt); len(p) > MaxPicturePrompt {
		r.Prompt = string(p[:MaxPicturePrompt])
	}
	body := map[string]any{"model": r.Model, "prompt": r.Prompt, "n": 1}
	if r.Aspect != "" {
		body["aspect_ratio"] = r.Aspect
	}
	if len(r.References) > 0 {
		refs := make([]map[string]any, len(r.References))
		for i, u := range r.References {
			refs[i] = map[string]any{"type": "image_url", "image_url": map[string]string{"url": u}}
		}
		body["input_references"] = refs
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, Usage{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	req, err := c.newRequest(ctx, http.MethodPost, c.openRouter(), "/images", bytes.NewReader(b))
	if err != nil {
		return nil, Usage{}, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, Usage{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, Usage{}, readHTTPError(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPictureResponse+1))
	if err != nil {
		return nil, Usage{}, err
	}
	if len(raw) > maxPictureResponse {
		return nil, Usage{}, errors.New("the picture is too big")
	}
	var out struct {
		Data []struct {
			B64       string `json:"b64_json"`
			MediaType string `json:"media_type"`
		} `json:"data"`
		Usage Usage `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, Usage{}, fmt.Errorf("decode the picture: %w", err)
	}
	var pics []Picture
	for _, d := range out.Data {
		data, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil || len(data) == 0 {
			continue
		}
		mime := d.MediaType
		if !strings.HasPrefix(mime, "image/") {
			mime = http.DetectContentType(data)
		}
		pics = append(pics, Picture{MIME: mime, Data: data})
	}
	if len(pics) == 0 {
		return nil, out.Usage, errors.New("the model sent no picture (it may have refused the description)")
	}
	return pics, out.Usage, nil
}
