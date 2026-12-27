package fake

import (
	"archive/zip"
	"bytes"
	"fmt"
	"html"
	"maps"
	"slices"
	"strings"
)

// The Office documents of the demo: the least of each that Word, Excel,
// PowerPoint and Quick Look open, written here, with nothing but Go.

const (
	xmlHead  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	relsNS   = "http://schemas.openxmlformats.org/package/2006/relationships"
	docRel   = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	typesNS  = "http://schemas.openxmlformats.org/package/2006/content-types"
	drawNS   = "http://schemas.openxmlformats.org/drawingml/2006/main"
	presNS   = "http://schemas.openxmlformats.org/presentationml/2006/main"
	sheetNS  = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	wordNS   = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	typeBase = "application/vnd.openxmlformats-officedocument."
)

// office packs the parts of a document, in the order given, the types first.
func office(parts ...[2]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := z.Create(p[0])
		if err != nil {
			panic(err) // only a write to memory, which does not fail
		}
		if _, err := w.Write([]byte(p[1])); err != nil {
			panic(err)
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// types are a package's [Content_Types].xml: its parts and what they are.
func types(overrides map[string]string) [2]string {
	var b strings.Builder
	b.WriteString(xmlHead + `<Types xmlns="` + typesNS + `">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>`)
	for _, part := range slices.Sorted(maps.Keys(overrides)) {
		fmt.Fprintf(&b, `<Override PartName="/%s" ContentType="%s"/>`, part, overrides[part])
	}
	b.WriteString(`</Types>`)
	return [2]string{"[Content_Types].xml", b.String()}
}

// rels are the relationships of the part at path: id to type and target.
func rels(path string, to ...[3]string) [2]string {
	var b strings.Builder
	b.WriteString(xmlHead + `<Relationships xmlns="` + relsNS + `">`)
	for _, r := range to {
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s/%s" Target="%s"/>`, r[0], docRel, r[1], r[2])
	}
	b.WriteString(`</Relationships>`)
	return [2]string{path, b.String()}
}

// docx is a Word document of a title and paragraphs.
func docx(title string, paragraphs ...string) []byte {
	var body strings.Builder
	fmt.Fprintf(&body, `<w:p><w:r><w:rPr><w:b/><w:sz w:val="40"/></w:rPr><w:t>%s</w:t></w:r></w:p>`, html.EscapeString(title))
	for _, p := range paragraphs {
		fmt.Fprintf(&body, `<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, html.EscapeString(p))
	}
	return office(
		types(map[string]string{"word/document.xml": typeBase + "wordprocessingml.document.main+xml"}),
		rels("_rels/.rels", [3]string{"rId1", "officeDocument", "word/document.xml"}),
		[2]string{"word/document.xml", xmlHead + `<w:document xmlns:w="` + wordNS + `"><w:body>` + body.String() +
			`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr></w:body></w:document>`},
	)
}

// xlsx is a workbook of one sheet, its first row the heads. A cell that
// reads as a number is one.
func xlsx(sheet string, rows ...[]string) []byte {
	var data strings.Builder
	for r, row := range rows {
		fmt.Fprintf(&data, `<row r="%d">`, r+1)
		for c, cell := range row {
			at := fmt.Sprintf("%c%d", 'A'+c, r+1)
			var n float64
			if _, err := fmt.Sscan(cell, &n); err == nil && r > 0 {
				fmt.Fprintf(&data, `<c r="%s"><v>%s</v></c>`, at, cell)
				continue
			}
			fmt.Fprintf(&data, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, at, html.EscapeString(cell))
		}
		data.WriteString(`</row>`)
	}
	return office(
		types(map[string]string{
			"xl/workbook.xml":          typeBase + "spreadsheetml.sheet.main+xml",
			"xl/worksheets/sheet1.xml": typeBase + "spreadsheetml.worksheet+xml",
		}),
		rels("_rels/.rels", [3]string{"rId1", "officeDocument", "xl/workbook.xml"}),
		[2]string{"xl/workbook.xml", xmlHead + `<workbook xmlns="` + sheetNS + `" xmlns:r="` + docRel + `"><sheets><sheet name="` +
			html.EscapeString(sheet) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		rels("xl/_rels/workbook.xml.rels", [3]string{"rId1", "worksheet", "worksheets/sheet1.xml"}),
		[2]string{"xl/worksheets/sheet1.xml", xmlHead + `<worksheet xmlns="` + sheetNS + `"><sheetData>` + data.String() + `</sheetData></worksheet>`},
	)
}

// pptx is a deck of slides of a title and lines each, 16:9.
func pptx(slides ...[]string) []byte {
	const w, h = 12192000, 6858000 // EMU: 13.33 by 7.5 inches
	shape := func(id int, name string, y, tall, size int, bold bool, text []string) string {
		var paras strings.Builder
		for _, t := range text {
			b := ""
			if bold {
				b = ` b="1"`
			}
			fmt.Fprintf(&paras, `<a:p><a:r><a:rPr lang="zh-CN" sz="%d"%s/><a:t>%s</a:t></a:r></a:p>`, size, b, html.EscapeString(t))
		}
		return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="%s"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`+
			`<p:spPr><a:xfrm><a:off x="838200" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr>`+
			`<p:txBody><a:bodyPr wrap="square"/><a:lstStyle/>%s</p:txBody></p:sp>`, id, name, y, w-2*838200, tall, paras.String())
	}
	tree := func(inner string) string {
		return `<p:cSld><p:spTree><p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>` +
			`<p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>` +
			inner + `</p:spTree></p:cSld>`
	}
	ns := `xmlns:a="` + drawNS + `" xmlns:r="` + docRel + `" xmlns:p="` + presNS + `"`
	over := map[string]string{
		"ppt/presentation.xml":              typeBase + "presentationml.presentation.main+xml",
		"ppt/slideMasters/slideMaster1.xml": typeBase + "presentationml.slideMaster+xml",
		"ppt/slideLayouts/slideLayout1.xml": typeBase + "presentationml.slideLayout+xml",
		"ppt/theme/theme1.xml":              typeBase + "theme+xml",
	}
	presRels := [][3]string{{"rId1", "slideMaster", "slideMasters/slideMaster1.xml"}, {"rId2", "theme", "theme/theme1.xml"}}
	var ids strings.Builder
	var parts [][2]string
	for i, s := range slides {
		n := i + 1
		part := fmt.Sprintf("ppt/slides/slide%d.xml", n)
		over[part] = typeBase + "presentationml.slide+xml"
		rid := fmt.Sprintf("rId%d", n+2)
		presRels = append(presRels, [3]string{rid, "slide", fmt.Sprintf("slides/slide%d.xml", n)})
		fmt.Fprintf(&ids, `<p:sldId id="%d" r:id="%s"/>`, 255+n, rid)
		body := shape(2, "Title", 1600000, 1200000, 4400, true, s[:1]) + shape(3, "Text", 3000000, 3000000, 2400, false, s[1:])
		parts = append(parts,
			[2]string{part, xmlHead + `<p:sld ` + ns + `>` + tree(body) + `<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`},
			rels(fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n), [3]string{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}))
	}
	out := [][2]string{
		types(over),
		rels("_rels/.rels", [3]string{"rId1", "officeDocument", "ppt/presentation.xml"}),
		[2]string{"ppt/presentation.xml", xmlHead + `<p:presentation ` + ns + `>` +
			`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>` +
			`<p:sldIdLst>` + ids.String() + `</p:sldIdLst>` +
			fmt.Sprintf(`<p:sldSz cx="%d" cy="%d"/><p:notesSz cx="%d" cy="%d"/>`, w, h, h, w) +
			`</p:presentation>`},
		rels("ppt/_rels/presentation.xml.rels", presRels...),
		[2]string{"ppt/slideMasters/slideMaster1.xml", xmlHead + `<p:sldMaster ` + ns + `>` +
			strings.Replace(tree(""), "<p:cSld>", `<p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`, 1) +
			`<p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/>` +
			`<p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rId1"/></p:sldLayoutIdLst></p:sldMaster>`},
		rels("ppt/slideMasters/_rels/slideMaster1.xml.rels",
			[3]string{"rId1", "slideLayout", "../slideLayouts/slideLayout1.xml"}, [3]string{"rId2", "theme", "../theme/theme1.xml"}),
		[2]string{"ppt/slideLayouts/slideLayout1.xml", xmlHead + `<p:sldLayout ` + ns + ` type="blank">` + tree("") +
			`<p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`},
		rels("ppt/slideLayouts/_rels/slideLayout1.xml.rels", [3]string{"rId1", "slideMaster", "../slideMasters/slideMaster1.xml"}),
		[2]string{"ppt/theme/theme1.xml", theme()},
	}
	return office(append(out, parts...)...)
}

// theme is the least theme a deck has: colors, fonts and three of each
// style.
func theme() string {
	color := func(name, hex string) string {
		return fmt.Sprintf(`<a:%s><a:srgbClr val="%s"/></a:%s>`, name, hex, name)
	}
	fill := `<a:solidFill><a:schemeClr val="phClr"/></a:solidFill>`
	line := `<a:ln w="9525"><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:ln>`
	effect := `<a:effectStyle><a:effectLst/></a:effectStyle>`
	return xmlHead + `<a:theme xmlns:a="` + drawNS + `" name="Demo"><a:themeElements>` +
		`<a:clrScheme name="Demo">` +
		`<a:dk1><a:sysClr val="windowText" lastClr="000000"/></a:dk1><a:lt1><a:sysClr val="window" lastClr="FFFFFF"/></a:lt1>` +
		color("dk2", "1F2937") + color("lt2", "F3F4F6") + color("accent1", "2563EB") + color("accent2", "16A34A") +
		color("accent3", "D97706") + color("accent4", "DC2626") + color("accent5", "7C3AED") + color("accent6", "0891B2") +
		color("hlink", "2563EB") + color("folHlink", "7C3AED") + `</a:clrScheme>` +
		`<a:fontScheme name="Demo"><a:majorFont><a:latin typeface="Helvetica Neue"/><a:ea typeface="PingFang SC"/><a:cs typeface=""/></a:majorFont>` +
		`<a:minorFont><a:latin typeface="Helvetica Neue"/><a:ea typeface="PingFang SC"/><a:cs typeface=""/></a:minorFont></a:fontScheme>` +
		`<a:fmtScheme name="Demo"><a:fillStyleLst>` + strings.Repeat(fill, 3) + `</a:fillStyleLst>` +
		`<a:lnStyleLst>` + strings.Repeat(line, 3) + `</a:lnStyleLst>` +
		`<a:effectStyleLst>` + strings.Repeat(effect, 3) + `</a:effectStyleLst>` +
		`<a:bgFillStyleLst>` + strings.Repeat(fill, 3) + `</a:bgFillStyleLst></a:fmtScheme>` +
		`</a:themeElements></a:theme>`
}
