package scene

import "testing"

// TestEachVideo finds the images that video draws into among a scene's
// images and its effects' inputs, not others.
func TestEachVideo(t *testing.T) {
	video, other, input := NewImageRGBA(2, 2, nil), NewImageRGBA(2, 2, nil), NewImageRGBA(2, 2, nil)
	video.Video, input.Video = &Video{}, &Video{}
	s := &Scene{}
	s.Ops = append(s.Ops, Op{Kind: OpImage, Image: video}, Op{Kind: OpImage, Image: other}, Op{Kind: OpImage})
	s.Effects = append(s.Effects, EffectOp{Images: [4]*Image{nil, input}})
	var got []*Image
	s.EachVideo(func(img *Image) { got = append(got, img) })
	if len(got) != 2 || got[0] != video || got[1] != input {
		t.Errorf("EachVideo found %v", got)
	}
}
