package theme

import "image/color"

// labelReadable is the contrast that the name of a label has on its ground. The
// theme did not choose these colors, so there is no reason to go below what is
// asked of web pages.
const labelReadable = 4.5

// Label is how a label looks that has the color c on its forge: its name in that
// color, on a ground that has some of it. The forge draws labels on a page of its
// own, and some colors there are nearly the background here, so the name is moved
// toward white or black until it can be read. A c without alpha is a label that
// has no color, and gets a ground without a hue.
func (t *Theme) Label(c color.RGBA) Fill {
	const share, plain = 0.28, 0.13
	ground := mix(t.back, opaque(c), share)
	ink := opaque(c)
	if c.A == 0 {
		lift := black
		if t.Dark {
			lift = white
		}
		ground, ink = mix(t.back, lift, plain), t.front
	}
	end := black
	if isDark(ground) {
		end = white
	}
	const steps = 20
	for i := range steps {
		if to := mix(ink, end, float64(i)/steps); contrast(to, ground) >= labelReadable {
			return Fill{ground, to}
		}
	}
	return Fill{ground, end}
}
