# Format: `nitf` (domain `eoir`) — spec

NITF 2.1 / NSIF 1.0 still-image files. The file header and each image
subheader are read; pixels stay in the file.

- `eoir.source.id`: header `OSTAID` (originating station).
- `eoir.source.format_version`: `FHDR` + `FVER` (`NITF02.10`).
- `eoir.artifact.id`: the file; `eoir.artifact.sha256` its hash; locator
  `record_id` = `<FTITLE or file>#<image segment index>`.
- `Timestamp`: image subheader `IDATIM`, otherwise file `FDT`.
- Markings: the file's security fields map to `marking.*` — `FSCLAS`
  (`U`, `R`, `C`, `S`, `T` → `U`, `CUI`, `C`, `S`, `TS`),
  `FSCTLH` and `FSCODE` → `marking.controls`, `FSREL` →
  `marking.releasability`. Image subheader `ISCLAS` and its fields apply to
  that image's event.
- `emitter.geo.location.*`: the image center from `IGEOLO` corners.

## Events

`nitf.image` — one per image segment. Body: `iid1`, `iid2`, `icat`,
`irep`, `nrows`, `ncols`, `nbands`, `abpp`, `ic` (compression), `igeolo`,
`tres` (names of TREs present).
