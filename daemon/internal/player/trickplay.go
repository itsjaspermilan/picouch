package player

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strconv"

	"github.com/itsjaspermilan/picouch/daemon/internal/jellyfin"
)

// trickplay locates seek thumbnails inside Jellyfin's tile images.
type trickplay struct {
	Info jellyfin.TrickplayInfo
}

// pickTrickplay chooses the thumbnail set closest to 320px wide.
func pickTrickplay(item *jellyfin.Item, mediaSourceID string) *trickplay {
	sets := item.Trickplay[mediaSourceID]
	if len(sets) == 0 {
		for _, s := range item.Trickplay {
			sets = s
			break
		}
	}
	var best *jellyfin.TrickplayInfo
	for _, info := range sets {
		if info.Width <= 0 || info.Interval <= 0 || info.TileWidth <= 0 || info.TileHeight <= 0 || info.ThumbnailCount <= 0 {
			continue
		}
		if best == nil || math.Abs(float64(info.Width-320)) < math.Abs(float64(best.Width-320)) {
			i := info
			best = &i
		}
	}
	if best == nil {
		return nil
	}
	return &trickplay{Info: *best}
}

// locate returns the tile number and the thumbnail's rectangle within it.
func (t *trickplay) locate(sec float64) (tile int, r image.Rectangle) {
	i := int(sec * 1000 / float64(t.Info.Interval))
	i = max(0, min(i, t.Info.ThumbnailCount-1))
	perTile := t.Info.TileWidth * t.Info.TileHeight
	tile = i / perTile
	n := i % perTile
	x := (n % t.Info.TileWidth) * t.Info.Width
	y := (n / t.Info.TileWidth) * t.Info.Height
	return tile, image.Rect(x, y, x+t.Info.Width, y+t.Info.Height)
}

// overlay is a bitmap placed on the OSD with mpv's overlay-add.
type overlay struct {
	id   int
	key  string // identifies the content and placement currently shown
	path string
}

const (
	overlayThumb  = 1
	overlayUpNext = 2
)

// writeBitmap stores bm where mpv can map it. Renaming over the old file keeps
// any mapping mpv still holds valid.
func writeBitmap(dir string, id int, bm *bitmap) (string, error) {
	path := filepath.Join(dir, "overlay-"+strconv.Itoa(id)+".bgra")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, bm.Pix, 0o600); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}
