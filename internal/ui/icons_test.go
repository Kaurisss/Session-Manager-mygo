package appui

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"my-app/internal/session"
)

func TestEmbeddedBrandAndAppIconsDecode(t *testing.T) {
	loadProviderIcons()

	png := AppIconPNG()
	if len(png) == 0 || appIconBitmap == nil {
		t.Fatalf("embedded app_icon.png failed to decode (bytes=%d bitmap=%v)", len(png), appIconBitmap != nil)
	}
	if _, err := ui.DecodeBitmap(png); err != nil {
		t.Fatalf("AppIconPNG() is not valid PNG bytes: %v", err)
	}

	for _, p := range session.AllProviders {
		hasPNG := providerImages[p.ID] != nil
		hasSVG := providerSVGs[p.ID] != nil
		if !hasPNG && !hasSVG {
			t.Fatalf("provider %q has neither decoded PNG bitmap nor decoded SVG asset", p.ID)
		}
	}
}
