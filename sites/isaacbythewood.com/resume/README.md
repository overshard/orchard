# resume

One Letter page, compiled by the Typst CLI and published at
`/static/pdfs/resume-isaac-bythewood.pdf`. The same words are the `/resume` page,
and a small PNG of the first page is the About page's thumbnail.

```
content.json   every word of it, read by resume.typ and embedded by resume.go
resume.typ     the PDF layout
seal.svg       the seal, without the screen version's speckle
seal.typ       turns seal.svg into a transparent PNG for resume.typ
fonts.sh       the site's woff2 fonts as TrueType, for Typst
```

## Building it

```sh
make frontend   # once, fonts.sh reads the fonts out of node_modules
make resume     # from this site's directory
```

That writes the PDF and the thumbnail into `frontend/public/pdfs/`, which Vite
copies into the bundle. Both are gitignored, and in the image they come from a
build stage, so no compiler ships at runtime. `make resume` skips with a
warning when typst or fonttools is missing. Debian has fonttools as
`python3-fonttools` with no command of its own, so the image runs it as
`python3 -m fontTools`, and it needs `python3-brotli` to read woff2. Without
either, `make resume FONTTOOLS="uvx --from fonttools[woff] fonttools"` works.

## Things to know before editing it

**No phone number, anywhere.** The page, the PDF and the thumbnail are all
public, so the email is the only contact, and a test fails if a phone number
comes back into content.json or a tel: link onto the page.

**One page, always.** Any added line needs one cut somewhere else. Check with
`pdfinfo` after a change.

**The fonts are named the way fonts.sh leaves them.** Newsreader comes out as
`Newsreader 16pt`, since its variable font has no named opsz 16 instance to
rename to. Typst falls back to another font without saying so when a name is
wrong, so `--ignore-system-fonts` is on to make a wrong name obvious.

**The seal is a picture in the PDF.** Its lettering as real text came out
ahead of the name when the PDF was read by a parser.

**CSS `line-height` and Typst `leading` are not the same quantity.**
`line-box()` in `resume.typ` puts the CSS half-leading back into the text
edges, so `leading` stays zero and the spacing matches the page.
