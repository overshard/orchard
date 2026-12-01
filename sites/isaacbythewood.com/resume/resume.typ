// The resume, one Letter page. Every word is in content.json, which the
// /resume page renders too, so the two can't disagree.

#let data = json("content.json")

// `--input web=1` leaves the phone off, for the About page thumbnail.
#let web = sys.inputs.at("web", default: "0") == "1"

// The web design is laid out in CSS pixels on an 816px sheet, and a CSS px is
// 0.75pt, so numbers here read the same as the stylesheet's.
#let px(n) = n * 0.75pt

#let ink = rgb("#17161a")
#let mute = rgb("#5b5852")
#let rule = rgb("#d8d3c8")
#let accent = rgb("#a3361f")

#let sans = "Schibsted Grotesk"
#let serif = "Newsreader 16pt"
#let mono = "IBM Plex Mono"

#set document(title: data.name + ", " + data.titles.at(0), author: data.name)
// seal.png comes from seal.typ, see the Makefile.
#set page(
  paper: "us-letter",
  margin: (top: px(30), bottom: px(18), x: px(46)),
  foreground: place(top + right, dx: px(-46), dy: px(30), rotate(-6deg, image("seal.png", width: px(100)))),
)
// A CSS line box is line-height tall with the glyphs centred in it. Typst's
// is the glyph extent with leading between lines, so these edges put the CSS
// box back and leading goes to zero.
#let line-box(h) = (top-edge: (0.8 + (h - 1) / 2) * 1em, bottom-edge: -(0.2 + (h - 1) / 2) * 1em)

#set text(font: serif, size: px(12.3), fill: ink, hyphenate: false, ..line-box(1.4))
#set par(leading: 0pt, spacing: 0pt, justify: false)

#let label-text(body, fill: mute, size: px(10), weight: 500, tracking: px(0.8)) = text(
  font: mono, size: size, weight: weight, fill: fill, tracking: tracking, body,
)

#let heading-rule(title) = block(above: px(12), below: px(7), grid(
  columns: (auto, 1fr),
  column-gutter: px(10),
  align: horizon,
  label-text(upper(title), fill: accent, weight: 600, tracking: px(1.6)),
  line(length: 100%, stroke: px(1) + rule),
))

#let role-head(org, title, dates) = grid(
  columns: (1fr, auto),
  align: (left + bottom, right + bottom),
  text(font: sans, size: px(15), weight: 700, ..line-box(1.2), org) + h(px(4)) + text(style: "italic", size: px(14), title),
  label-text(dates, size: px(10), tracking: px(0.8)),
)

// Header: name, titles and contact on the left, the seal on the right.
#grid(
  columns: (1fr, px(104)),
  column-gutter: px(20),
  [
    #text(font: sans, size: px(46), weight: 800, tracking: px(-1.4), ..line-box(0.95), data.name)
    #v(px(8))
    #text(font: sans, size: px(14), weight: 600, ..line-box(1.35))[
      #data.titles.join(text(fill: accent, weight: 800)[#h(px(5))·#h(px(5))])
    ]
    #v(px(8))
    #{
      let items = (data.location,)
      if not web { items.push(data.phone) }
      items.push(link("mailto:" + data.email, data.email))
      for l in data.links { items.push(link(l.url, l.label)) }
      text(font: mono, size: px(10), fill: ink, ..line-box(1.5), items.join(h(px(18))))
    }
  ],
  [],
)

#heading-rule("Summary")
#text(size: px(12.8), ..line-box(1.5), data.summary)

// The range strip: a line from legacy to bleeding edge, one stop per column.
#v(px(12))
#{
  let n = data.range.len()
  block(width: 100%, {
    place(top + left, dy: px(3), line(length: 100% - px(8), stroke: px(2) + gradient.linear(mute, ink, accent)))
    place(top + right, dy: px(-0.5), polygon(fill: accent, (0pt, 0pt), (px(9), px(4.5)), (0pt, px(9))))
    grid(
      columns: (1fr,) * n,
      ..data.range.enumerate().map(((i, stop)) => {
        let last = i == n - 1
        box(inset: (right: px(2)), stack(
          circle(radius: px(4), fill: if last { accent } else { white }, stroke: px(1.5) + if last { accent } else { ink }),
          v(px(5)),
          text(font: sans, size: px(11), weight: 600, ..line-box(1.2), stop.title),
          v(px(2)),
          label-text(stop.detail, size: px(9.4), weight: 400, tracking: 0pt),
        ))
      }),
    )
  })
  v(px(3))
  grid(
    columns: (1fr, 1fr),
    label-text("LEGACY", size: px(9), weight: 600, tracking: px(1.4)),
    align(right, label-text("BLEEDING EDGE", fill: accent, size: px(9), weight: 600, tracking: px(1.4))),
  )
}

// Four figures between two ink rules.
#v(px(12))
#block(
  width: 100%,
  stroke: (top: px(1) + ink, bottom: px(1) + ink),
  grid(
    columns: (1fr,) * data.impact.len(),
    stroke: (x, y) => if x > 0 { (left: px(1) + rule) },
    inset: (x, y) => (
      top: px(7), bottom: px(8),
      left: if x == 0 { 0pt } else { px(10) },
      right: if x == data.impact.len() - 1 { 0pt } else { px(10) },
    ),
    ..data.impact.map(t => [
      #text(font: mono, size: px(17), weight: 600, tracking: px(-0.5), ..line-box(1.1), t.figure)
      #v(px(3))
      #text(size: px(10.8), fill: mute, ..line-box(1.28), t.label)
    ]),
  ),
)

#heading-rule("Experience")
#for (i, role) in data.roles.enumerate() {
  block(above: if i == 0 { 0pt } else { px(9) }, below: 0pt, {
    role-head(role.org, role.title, role.dates)
    v(px(3))
    if "bullets" in role {
      for b in role.bullets {
        block(above: px(3.5), below: 0pt, grid(
          columns: (px(13), 1fr),
          box(inset: (top: px(4.5)), rect(width: px(5), height: px(5), fill: accent)),
          [#text(font: sans, size: px(12), weight: 700, b.label + ".") #b.text],
        ))
      }
    } else {
      role.text
    }
  })
}

#heading-rule("Skills and education")
#grid(
  columns: (px(136), 1fr),
  column-gutter: px(12),
  row-gutter: px(5),
  ..data.skills.map(s => (
    label-text(upper(s.label), fill: ink, size: px(9.6), weight: 600, tracking: px(1)),
    s.text,
  )).flatten(),
)
