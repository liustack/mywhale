package avatar

func (p *painter) face() Part {
	r, k := &p.rig, p.rig.k
	eye := r.at(p.an.eyeAt, p.an.eyeUp)
	face := Part{ID: PartFace, Pivot: eye}
	ang := p.angleAt(p.an.eyeAt)

	if p.detail > small {
		w := 1.7 * k
		if p.detail == medium {
			w = 2.4 * k
		}
		mouth := p.mouthLine()
		end := mouth[1].P[2]
		at := func(x, y float64) Point { return end.add(Point{x, y}.rotate(ang).mul(k)) }
		switch p.state { // 嘴角的小弯
		case Blocked:
			mouth.cubic(at(-1.4, .4), at(-2.8, 1.4), at(-3.4, 3.4))
		case Done:
			mouth.cubic(at(-1.4, -.7), at(-2.6, -1.8), at(-2.8, -3.6))
		default:
			mouth.cubic(at(-1.2, -.6), at(-2.2, -1.6), at(-2.4, -3))
		}
		face.Shapes = append(face.Shapes, Shape{Path: mouth, Stroke: &Stroke{mixColor(p.Body, p.Ink, .6), w}})
	}
	if p.detail == full && (p.jitter.blush || p.state == Done) {
		c := eye.add(Point{-4, 8.6}.rotate(ang).mul(k))
		blush := lch{0.72, 0.17, 15}.color()
		face.Shapes = append(face.Shapes, Shape{Path: circle(c, 6*k), Fill: radial(c, 6*k, blush, .6)})
	}
	face.Children = []Part{p.eye(eye, ang)}
	return face
}

func (p *painter) eye(c Point, ang float64) Part {
	k := p.rig.k
	rad := (4.5 + .35*p.jitter.eye) * k
	switch p.detail {
	case medium:
		rad *= 1.2
	case small:
		rad *= 1.55
	}
	out := Part{ID: PartEye, Pivot: c}
	add := func(s Shape) { out.Shapes = append(out.Shapes, s) }
	ink := p.Ink
	white := Color{255, 255, 255, 1}
	dark := p.Body.lch().L < .5

	if p.state == Done { // 眯眼笑
		if dark {
			ink = white
		}
		arc := Path{}
		at := func(x, y float64) Point { return c.add(Point{x * rad, y * rad}.rotate(ang)) }
		arc.move(at(-1.25, .45))
		arc.cubic(at(-.8, -1.05), at(.8, -1.05), at(1.25, .45))
		add(Shape{Path: arc, Stroke: &Stroke{ink, rad * .62}})
		return out
	}

	gaze, brow, base := Point{.12, 0}, c, rad
	switch p.state {
	case Thinking:
		gaze = Point{.34, -.42}
	case Waiting:
		gaze = Point{0, 0}
		rad *= 1.12
	case Working:
		gaze = Point{.36, .22}
	case Blocked:
		gaze = Point{.02, .36}
	}
	if p.jitter.roundEyes || dark {
		add(Shape{Path: ellipse(c, rad*1.3, rad*1.3, ang), Fill: solid(white)})
		c = c.add(gaze.mul(rad).rotate(ang))
		rad *= .92
	}
	add(Shape{Path: ellipse(c, rad*.9, rad*1.02, ang), Fill: solid(ink)})
	if p.detail > small {
		add(Shape{Path: circle(c.add(Point{.28, -.36}.add(gaze.mul(.4)).mul(rad)), rad*.34), Fill: solid(white)})
	}
	if p.state == Blocked && p.detail > small { // 发愁的眉毛
		ink := p.Ink
		if dark {
			ink = white
		}
		at := func(x, y float64) Point { return brow.add(Point{x * base, y * base}.rotate(ang)) }
		q := Path{}
		q.move(at(-1.1, -1.72))
		q.cubic(at(-.4, -1.85), at(.3, -2.1), at(.9, -2.55))
		add(Shape{Path: q, Stroke: &Stroke{ink, base * .36}})
	}
	return out
}
