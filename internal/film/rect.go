package film

import "image"

func (r Rect) bounded(b image.Rectangle) bool {
	return r.X >= 0 && r.Y >= 0 && r.Width > 0 && r.Height > 0 && r.X <= b.Dx() && r.Y <= b.Dy() && r.Width <= b.Dx()-r.X && r.Height <= b.Dy()-r.Y
}
func (r Rect) rect() image.Rectangle { return image.Rect(r.X, r.Y, r.X+r.Width, r.Y+r.Height) }
