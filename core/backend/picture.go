package backend

import (
	"context"

	"github.com/aslamabdurrohim/gotong/core/app"
)

// ---- Pictures ----

// Pictures returns Settings → Pictures.
func (c *Backend) Pictures() (app.PictureSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PictureSettings{}, err
	}
	return a.Pictures(), nil
}

// SetPictures sets the image model agents make pictures with ("" = off).
func (c *Backend) SetPictures(model string) (app.PictureSettings, error) {
	a, err := c.appCore()
	if err != nil {
		return app.PictureSettings{}, err
	}
	return a.SetPictures(model)
}

// PictureModels lists OpenRouter's models that make pictures.
func (c *Backend) PictureModels() ([]app.PictureModel, error) {
	a, err := c.appCore()
	if err != nil {
		return nil, err
	}
	return a.PictureModels(context.Background())
}
