package app

// Pictures: agents make pictures with make_picture, using the OpenRouter
// image model from Settings → Pictures. Off until a model is picked. The
// picture is sent with the agent's reply; its cost is in Usage.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/aslamabdurrohim/gotong/core/agent"
	"github.com/aslamabdurrohim/gotong/core/config"
	"github.com/aslamabdurrohim/gotong/core/llm"
	"github.com/aslamabdurrohim/gotong/core/service"
	"github.com/aslamabdurrohim/gotong/core/tools"
)

// PictureSettings is Settings → Pictures as the app shows it.
type PictureSettings struct {
	Model string `json:"model"` // "" = off
	Ready bool   `json:"ready"` // the server has an OpenRouter key
}

// PictureModel is one model that makes pictures.
type PictureModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Pictures returns Settings → Pictures.
func (a *App) Pictures() PictureSettings {
	a.settingsMu.Lock()
	s := PictureSettings{Model: a.settings.PictureModel}
	a.settingsMu.Unlock()
	s.Ready = a.LLM != nil && a.LLM.HasKey()
	return s
}

// SetPictures sets the image model ("" = agents can't make pictures).
func (a *App) SetPictures(model string) (PictureSettings, error) {
	model = strings.TrimSpace(model)
	switch {
	case strings.ContainsAny(model, " \t\r\n") || len(model) > 200:
		return a.Pictures(), errors.New("model: that does not look like a model ID (for example google/gemini-2.5-flash-image)")
	case llm.IsLocal(model):
		return a.Pictures(), errors.New("model: pictures use an OpenRouter image model, not a local one")
	}
	a.settingsMu.Lock()
	if fresh, err := config.LoadSettings(a.dir); err == nil {
		a.settings = fresh
	}
	a.settings.PictureModel = model
	err := config.SaveSettings(a.dir, a.settings)
	a.settingsMu.Unlock()
	return a.Pictures(), err
}

// PictureModels lists OpenRouter's models that make pictures.
func (a *App) PictureModels(ctx context.Context) ([]PictureModel, error) {
	if a.LLM == nil {
		return nil, errors.New("not ready")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ms, err := a.LLM.ListPictureModels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PictureModel, 0, len(ms))
	for _, m := range ms {
		out = append(out, PictureModel{ID: m.ID, Name: m.Name})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func (a *App) pictureModel() string {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	return a.settings.PictureModel
}

// addPictureTool adds make_picture. Agents see it only while a picture
// model is set and the server has an OpenRouter key.
func (a *App) addPictureTool(h *tools.FuncHost, svc func() *service.Service) {
	h.Add(tools.FuncTool{
		Tool: tools.Tool{
			Name: service.PictureTool,
			Description: "Make a picture (a drawing, photo-like image, logo, diagram sketch …) from a description. " +
				"The picture is sent with your reply. Describe it fully: subject, style, colors, layout, any text in it. " +
				"To change or follow a picture sent in this channel, give its file id in files. " +
				fmt.Sprintf("Each picture costs money: make one unless asked for more (at most %d per reply).", service.MaxPicturesPerReply),
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"prompt":{"type":"string","description":"What the picture shows, in detail"},` +
				`"aspect_ratio":{"type":"string","enum":["1:1","16:9","9:16","3:2","2:3","4:3","3:4","4:5"],"description":"The shape; leave out for the model's default"},` +
				`"files":{"type":"array","items":{"type":"string"},"description":"Ids of pictures in this channel to start from (file_…)"}},` +
				`"required":["prompt"]}`),
		},
		Available: func(context.Context) bool {
			return a.pictureModel() != "" && a.LLM != nil && a.LLM.HasKey()
		},
		WithImages: func(ctx context.Context, args json.RawMessage) (tools.Result, error) {
			return a.makePicture(ctx, svc(), args)
		},
	})
}

func (a *App) makePicture(ctx context.Context, s *service.Service, args json.RawMessage) (tools.Result, error) {
	var in struct {
		Prompt string   `json:"prompt"`
		Aspect string   `json:"aspect_ratio"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return tools.Result{}, err
	}
	t := agent.TurnFrom(ctx)
	if s == nil || t == nil {
		return tools.Result{}, errors.New("make_picture only works in a reply in a channel")
	}
	model := a.pictureModel()
	if model == "" {
		return tools.Result{}, errors.New("pictures are off; the user can pick a model in Settings → Pictures")
	}
	if t.Use(service.PictureTool) > service.MaxPicturesPerReply {
		return tools.Result{}, fmt.Errorf("you already made %d pictures in this reply", service.MaxPicturesPerReply)
	}
	req := llm.PictureRequest{Model: model, Prompt: in.Prompt, Aspect: strings.TrimSpace(in.Aspect)}
	for _, id := range in.Files {
		ref, err := s.PictureReference(ctx, id)
		if err != nil {
			return tools.Result{}, err
		}
		req.References = append(req.References, ref)
	}
	pics, usage, err := a.LLM.MakePicture(ctx, req)
	t.AddUsage(usage) // a refusal can cost too
	if err != nil {
		return tools.Result{}, err
	}
	r := tools.Result{Text: fmt.Sprintf("Made the picture with %s. It is sent with your reply; don't describe it again in detail.", model)}
	for _, p := range pics {
		r.Images = append(r.Images, tools.Image{MIME: p.MIME, Data: p.Data})
	}
	return r, nil
}
