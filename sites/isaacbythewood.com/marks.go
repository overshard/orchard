package main

import (
	"fmt"
	"hash/fnv"
	"html/template"
	"strconv"
)

var numerals = []string{"I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X"}

// plateNumeral turns a pour's file number into the plate it is printed as,
// so 000 is Plate I.
func plateNumeral(number string) string {
	n, err := strconv.Atoi(number)
	if err != nil || n < 0 || n >= len(numerals) {
		return number
	}
	return numerals[n]
}

// seal draws the rubber stamp. Every id gets its own wear pattern and its own
// ids inside the SVG, since two seals on one page would otherwise share a mask.
func seal(id string, size int, tilt float64) template.HTML {
	h := fnv.New32a()
	h.Write([]byte(id))
	a, b := h.Sum32()%97+1, h.Sum32()%53+1
	k := "seal-" + id
	return template.HTML(fmt.Sprintf(`<svg class="seal" role="img" aria-label="Seal of Isaac Bythewood, Elkin, North Carolina" width="%[1]d" height="%[1]d" viewBox="0 0 180 180" style="--tilt: %[2]gdeg">
<defs>
<path id="%[3]s-t" d="M28,90 A62,62 0 0,1 152,90"/>
<path id="%[3]s-b" d="M20,90 A70,70 0 0,0 160,90"/>
<pattern id="%[3]s-h" width="3.5" height="3.5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="3.5" stroke="currentColor" stroke-width="1.3"/></pattern>
<filter id="%[3]s-w" x="0" y="0" width="100%%" height="100%%" color-interpolation-filters="sRGB">
<feTurbulence type="fractalNoise" baseFrequency="0.85" numOctaves="2" seed="%[4]d" result="fine"/>
<feTurbulence type="fractalNoise" baseFrequency="0.03" numOctaves="2" seed="%[5]d" result="big"/>
<feComposite in="fine" in2="big" operator="arithmetic" k1="0" k2="0.4" k3="1" k4="-0.1" result="mix"/>
<feColorMatrix in="mix" type="matrix" values="0 0 0 0 1  0 0 0 0 1  0 0 0 0 1  3.2 0 0 0 -0.3"/>
</filter>
<mask id="%[3]s-m" maskUnits="userSpaceOnUse" x="0" y="0" width="180" height="180"><rect width="180" height="180" fill="#fff" filter="url(#%[3]s-w)"/></mask>
</defs>
<g mask="url(#%[3]s-m)" fill="none" stroke="currentColor">
<circle cx="90" cy="90" r="87" stroke-width="3.5"/>
<circle cx="90" cy="90" r="82" stroke-width="1.2"/>
<circle cx="90" cy="90" r="56" stroke-width="1.2"/>
<circle cx="90" cy="90" r="52" stroke-width="2.8"/>
<text stroke="none" fill="currentColor" font-family="IBM Plex Mono" font-weight="600" font-size="13" letter-spacing="2.6" text-anchor="middle"><textPath href="#%[3]s-t" startOffset="50%%">ISAAC BYTHEWOOD</textPath></text>
<text stroke="none" fill="currentColor" font-family="IBM Plex Mono" font-weight="600" font-size="11" letter-spacing="2.2" text-anchor="middle"><textPath href="#%[3]s-b" startOffset="50%%">ELKIN · NORTH CAROLINA</textPath></text>
<path stroke="none" fill="currentColor" d="M0 -6 L1.8 -1.9 6 -1.9 2.6 0.8 3.9 5 0 2.5 -3.9 5 -2.6 0.8 -6 -1.9 -1.8 -1.9Z" transform="translate(24 92)"/>
<path stroke="none" fill="currentColor" d="M0 -6 L1.8 -1.9 6 -1.9 2.6 0.8 3.9 5 0 2.5 -3.9 5 -2.6 0.8 -6 -1.9 -1.8 -1.9Z" transform="translate(156 92)"/>
<line x1="60" y1="118" x2="120" y2="118" stroke-width="1.6"/>
<line x1="66" y1="122" x2="114" y2="122" stroke-width="0.9"/>
<path d="M87 118 L88 98 L84 92 M88 98 L92 90 M90 118 L91 99 L96 93" stroke-width="2.4" stroke-linecap="round"/>
<circle cx="75" cy="85" r="13" fill="url(#%[3]s-h)" stroke-width="1.6"/>
<circle cx="105" cy="85" r="13" fill="url(#%[3]s-h)" stroke-width="1.6"/>
<circle cx="90" cy="72" r="17" fill="url(#%[3]s-h)" stroke-width="1.6"/>
<circle cx="83" cy="80" r="2.4" fill="currentColor" stroke="none"/>
<circle cx="99" cy="70" r="2.4" fill="currentColor" stroke="none"/>
<circle cx="108" cy="88" r="2.4" fill="currentColor" stroke="none"/>
<circle cx="72" cy="90" r="2.4" fill="currentColor" stroke="none"/>
</g>
</svg>`, size, tilt, k, a, b))
}

// red is a redaction bar. There is nothing under it, the width is all it has.
func red(width, exemption string) template.HTML {
	return template.HTML(fmt.Sprintf(`<span class="red" role="img" aria-label="Redacted" style="width: %s"></span><span class="foia">%s</span>`,
		template.HTMLEscapeString(width), template.HTMLEscapeString(exemption)))
}
