package app

import "testing"

// TestProductPictures gives every colour a picture: the photo when the
// build has it, the drawing otherwise, and the drawing parses in each.
func TestProductPictures(t *testing.T) {
	for _, c := range ProductColors {
		if _, err := mouseDrawing(c.Hex); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		if productPicture(c.Key) == nil {
			t.Errorf("%s: no picture", c.Name)
		}
	}
}
