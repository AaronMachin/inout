package app

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/AaronMachin/inout/internal/theme"
)

// Dim lowers the brightness of every foreground and background colour in a
// rendered view by amount (0.3 takes a third off), and gives plain cells
// the theme's muted colour. It rewrites only colour parameters, so the text
// and the width of every cell are unchanged. Offers, confirmations and the
// palette draw over a dimmed screen; the key popup and toasts do not.
func Dim(view string, amount float64) string {
	return dimWith(view, amount, theme.Default().Muted)
}

func dimWith(view string, amount float64, muted color.Color) string {
	r, g, b, _ := muted.RGBA()
	mutedFg := "\x1b[38;2;" + strconv.Itoa(int(r>>8)) + ";" + strconv.Itoa(int(g>>8)) + ";" + strconv.Itoa(int(b>>8)) + "m"
	factor := 1 - min(max(amount, 0), 1)
	var out strings.Builder
	out.WriteString(mutedFg)
	for i := 0; i < len(view); {
		if view[i] != 0x1b || i+1 >= len(view) {
			j := strings.IndexByte(view[i+1:], 0x1b)
			if j < 0 {
				j = len(view) - i - 1
			}
			out.WriteString(view[i : i+1+j])
			i += 1 + j
			continue
		}
		switch view[i+1] {
		case '[': // CSI: parameters, then a final byte
			end := i + 2
			for end < len(view) && (view[end] < 0x40 || view[end] > 0x7e) {
				end++
			}
			if end >= len(view) {
				out.WriteString(view[i:])
				return out.String()
			}
			if view[end] == 'm' {
				params, reset := dimSGR(view[i+2:end], factor)
				out.WriteString("\x1b[" + params + "m")
				if reset {
					out.WriteString(mutedFg)
				}
			} else {
				out.WriteString(view[i : end+1])
			}
			i = end + 1
		case ']': // OSC: up to BEL or ST, copied as it is
			end := i + 2
			for end < len(view) && view[end] != 0x07 && !(view[end] == 0x1b && end+1 < len(view) && view[end+1] == '\\') {
				end++
			}
			if end < len(view) && view[end] == 0x1b {
				end++
			}
			end = min(end+1, len(view))
			out.WriteString(view[i:end])
			i = end
		default:
			out.WriteString(view[i : i+2])
			i += 2
		}
	}
	return out.String()
}

// dimSGR rewrites one SGR's parameters. reset is true when it leaves the
// foreground at the terminal's default, so the muted colour goes back on.
func dimSGR(params string, factor float64) (out string, reset bool) {
	if params == "" {
		return "0", true
	}
	parts := strings.Split(params, ";")
	var res []string
	truecolor := func(base string, r, g, b int) string {
		return base + ";2;" + strconv.Itoa(scale(r, factor)) + ";" + strconv.Itoa(scale(g, factor)) + ";" + strconv.Itoa(scale(b, factor))
	}
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		// The colon form: 38:2::r:g:b or 38:5:n.
		if strings.Contains(p, ":") {
			res = append(res, dimColon(p, factor))
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			res = append(res, p)
			continue
		}
		switch {
		case n == 0 || n == 39:
			reset = true
			res = append(res, p)
		case n >= 30 && n <= 37, n >= 90 && n <= 97:
			r, g, b := basicRGB(n%10, n >= 90)
			res = append(res, truecolor("38", r, g, b))
			reset = false
		case n >= 40 && n <= 47:
			r, g, b := basicRGB(n-40, false)
			res = append(res, truecolor("48", r, g, b))
		case n >= 100 && n <= 107:
			r, g, b := basicRGB(n-100, true)
			res = append(res, truecolor("48", r, g, b))
		case n == 38 || n == 48 || n == 58:
			base := p
			switch {
			case i+2 < len(parts) && parts[i+1] == "5":
				idx, _ := strconv.Atoi(parts[i+2])
				r, g, b := xtermRGB(idx)
				res = append(res, truecolor(base, r, g, b))
				i += 2
			case i+4 < len(parts) && parts[i+1] == "2":
				r, _ := strconv.Atoi(parts[i+2])
				g, _ := strconv.Atoi(parts[i+3])
				b, _ := strconv.Atoi(parts[i+4])
				res = append(res, truecolor(base, r, g, b))
				i += 4
			default:
				res = append(res, parts[i:]...)
				i = len(parts)
			}
			if n == 38 {
				reset = false
			}
		default:
			res = append(res, p)
		}
	}
	return strings.Join(res, ";"), reset
}

// dimColon rewrites a colon-form colour parameter.
func dimColon(p string, factor float64) string {
	f := strings.Split(p, ":")
	if len(f) < 3 || (f[0] != "38" && f[0] != "48" && f[0] != "58") {
		return p
	}
	atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
	switch f[1] {
	case "5":
		r, g, b := xtermRGB(atoi(f[2]))
		return f[0] + ":2::" + strconv.Itoa(scale(r, factor)) + ":" + strconv.Itoa(scale(g, factor)) + ":" + strconv.Itoa(scale(b, factor))
	case "2":
		rgb := f[len(f)-3:]
		return f[0] + ":2::" + strconv.Itoa(scale(atoi(rgb[0]), factor)) + ":" + strconv.Itoa(scale(atoi(rgb[1]), factor)) + ":" + strconv.Itoa(scale(atoi(rgb[2]), factor))
	}
	return p
}

func scale(v int, factor float64) int {
	return int(float64(min(max(v, 0), 255))*factor + 0.5)
}

// basicRGB is one of the 16 basic colours (0-7, then bright), as xterm draws them.
func basicRGB(i int, bright bool) (r, g, b int) {
	if bright {
		i += 8
	}
	c := [16][3]int{
		{0, 0, 0}, {205, 0, 0}, {0, 205, 0}, {205, 205, 0}, {0, 0, 238}, {205, 0, 205}, {0, 205, 205}, {229, 229, 229},
		{127, 127, 127}, {255, 0, 0}, {0, 255, 0}, {255, 255, 0}, {92, 92, 255}, {255, 0, 255}, {0, 255, 255}, {255, 255, 255},
	}[i&15]
	return c[0], c[1], c[2]
}

// xtermRGB is a 256-colour index as a colour: the 16 basic ones, the 6x6x6
// cube, then the greys.
func xtermRGB(i int) (r, g, b int) {
	switch {
	case i < 0 || i > 255:
		return 0, 0, 0
	case i < 8:
		return basicRGB(i, false)
	case i < 16:
		return basicRGB(i-8, true)
	case i < 232:
		i -= 16
		level := func(n int) int {
			if n == 0 {
				return 0
			}
			return 55 + 40*n
		}
		return level(i / 36), level(i / 6 % 6), level(i % 6)
	}
	v := 8 + 10*(i-232)
	return v, v, v
}
