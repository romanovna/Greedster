package ui

import (
	"fmt"
	"math"
	"slices"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

// pet is the hamster in the mood of a month. A tap has it act that mood out for a moment.
type pet struct {
	widget.BaseWidget
	mood           mood
	size           fyne.Size
	behind, before *picture        // its body, its coins and paws: they stay put, but for the paw that writes
	heads          *fyne.Container // at rest first, then those of the reaction on its way, one shown: each is drawn once, before it starts
	looks          []look          // of each of heads
	acting         *fyne.Animation // that reaction, nil at rest
}

func newPet(width, height float32) *pet {
	p := &pet{mood: moodSleep, size: fyne.NewSize(width, height), looks: []look{looks[moodSleep]}}
	behind, head, before := p.layers(p.looks[0])
	p.behind, p.heads, p.before = p.picture(behind), container.NewStack(p.picture(head)), p.picture(before)
	p.ExtendBaseWidget(p)
	return p
}

func (p *pet) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(container.NewStack(p.behind, p.heads, p.before))
}

func (p *pet) layers(l look) (behind, head, before fyne.Resource) {
	b, h, f := hamster(l)
	sheet := func(name, shapes string) fyne.Resource { return hamsterSVG(name, 400, 300, shapes) }
	return sheet("hamster-behind-"+l.pose, b), sheet(fmt.Sprintf("hamster-head-%v", l), h), sheet("hamster-before-"+l.pose, f)
}

func (p *pet) picture(r fyne.Resource) *picture { return newPicture(r, p.size.Width, p.size.Height) }

func (p *pet) setMood(m mood) {
	if m == p.mood {
		return // a sync that changes nothing here must not cut a reaction short
	}
	p.rest()
	p.mood, p.looks[0] = m, looks[m]
	behind, head, before := p.layers(p.looks[0])
	p.behind.SetResource(behind)
	p.heads.Objects[0].(*picture).SetResource(head)
	p.before.SetResource(before)
}

// beat is a moment of a reaction: the hamster looks so and its head gets to x, y from where it was, both in parts of its height.
type beat struct {
	look look
	x, y float32
	last time.Duration
}

// reactions are what a tap on the hamster gets, by its mood; after them it looks as before.
var reactions = func() map[mood][]beat {
	with := func(m mood, change func(*look)) look {
		l := looks[m]
		change(&l)
		return l
	}
	const ms = time.Millisecond

	cries := with(moodMinus, func(l *look) { l.eyes, l.tears = "shut", 1 })
	weeps := cries
	weeps.tears = 2

	blinks := with(moodCalm, func(l *look) { l.eyes = "shut" })
	hopes := with(moodCalm, func(l *look) { l.mouth = "smile" })

	other := with(moodNorm, func(l *look) { l.eyes = "other" })
	fond := with(moodNorm, func(l *look) { l.hearts = 1 })
	loves := with(moodNorm, func(l *look) { l.eyes, l.mouth, l.hearts = "happy", "open", 2 })

	laughs := with(moodPlus, func(l *look) { l.coins = 1 })
	rich := with(moodPlus, func(l *look) { l.eyes, l.coins = "gold", 2 })

	woken := with(moodSleep, func(l *look) { l.eyes, l.mouth, l.zzz = "big", "oh", false })
	drowsy := with(moodSleep, func(l *look) { l.zzz = false })

	writes := with(moodWork, func(l *look) { l.mouth = "smile" })
	nods := with(moodWork, func(l *look) { l.eyes = "shut" })

	return map[mood][]beat{
		moodMinus: { // shakes its head and sheds a tear
			{cries, -0.05, 0, 90 * ms}, {cries, 0.05, 0, 140 * ms}, {cries, -0.05, 0, 140 * ms}, {cries, 0.05, 0, 140 * ms},
			{cries, 0, 0, 90 * ms}, {weeps, 0, 0.03, 200 * ms}, {weeps, 0, 0.03, 700 * ms}, {weeps, 0, 0, 150 * ms},
		},
		moodCalm: { // nods with its eyes shut, looks about and smiles after all
			{blinks, 0, 0.03, 150 * ms}, {blinks, 0, 0, 150 * ms}, {hopes, -0.04, 0, 200 * ms}, {hopes, 0.04, 0, 250 * ms},
			{hopes, 0, 0, 200 * ms}, {hopes, 0, 0, 700 * ms},
		},
		moodNorm: { // winks with the other eye, and back, and gives its heart
			{other, -0.05, 0, 200 * ms}, {other, -0.05, 0, 100 * ms}, {fond, 0.05, 0, 250 * ms}, {fond, 0.05, 0, 100 * ms},
			{loves, 0, -0.07, 150 * ms}, {loves, 0, 0, 150 * ms}, {loves, 0, 0, 700 * ms},
		},
		moodPlus: { // hops behind its heap, coins fly and fill its eyes
			{laughs, 0, -0.07, 130 * ms}, {laughs, 0, 0, 130 * ms}, {rich, 0, -0.07, 130 * ms}, {rich, 0, 0, 130 * ms},
			{laughs, 0, -0.07, 130 * ms}, {laughs, 0, 0, 130 * ms}, {rich, 0, -0.04, 100 * ms}, {rich, 0, 0, 100 * ms}, {rich, 0, 0, 700 * ms},
		},
		moodSleep: { // starts up, looks about and drops off again
			{woken, 0, -0.1, 100 * ms}, {woken, 0, 0, 130 * ms}, {woken, 0, 0, 350 * ms}, {woken, -0.04, 0, 150 * ms},
			{woken, -0.04, 0, 200 * ms}, {woken, 0.04, 0, 200 * ms}, {woken, 0.04, 0, 200 * ms}, {drowsy, 0, 0.03, 300 * ms}, {drowsy, 0, 0, 400 * ms},
		},
		moodWork: { // its eyes follow the pencil along three lines, see scribble, and blink between them
			{writes, 0.03, 0.02, penLine * 9 / 10}, {nods, -0.01, 0, penLine / 10}, {writes, 0.03, 0.02, penLine * 9 / 10}, {nods, -0.01, 0, penLine / 10},
			{writes, 0.03, 0.02, penLine * 9 / 10}, {nods, 0, 0, penLine / 10},
		},
	}
}()

// penLine is how long the hamster writes a line in its ledger.
const penLine = 1200 * time.Millisecond

// scribble is where the writing hand is after into the work: along the line, up and down, and quickly back; in parts of
// the hamster's height.
func scribble(after time.Duration) (x, y float32) {
	done := math.Mod(float64(after)/float64(penLine), 1)
	way := min(done/0.85, (1-done)/0.15)
	return float32(0.3 * way), float32(-0.03*way + 0.012*math.Sin(50*done))
}

func (p *pet) Tapped(*fyne.PointEvent) {
	if p.acting == nil && fyne.CurrentApp().Settings().ShowAnimations() {
		p.acting = p.reaction()
		p.acting.Start()
	}
}

// reaction gets the faces of what a tap brings ready, and returns it to be started.
func (p *pet) reaction() *fyne.Animation {
	beats := reactions[p.mood]
	var whole time.Duration
	for _, b := range beats {
		whole += b.last
		if !slices.Contains(p.looks, b.look) {
			p.looks = append(p.looks, b.look)
			_, head, _ := p.layers(b.look)
			pic := p.picture(head)
			pic.Hide()
			p.heads.Add(pic)
		}
	}
	return &fyne.Animation{Duration: whole, Curve: fyne.AnimationLinear, Tick: func(done float32) {
		if done == 1 {
			p.acting = nil // over by itself
			p.rest()
			return
		}
		p.act(beats, time.Duration(float64(done)*float64(whole)))
	}}
}

// act shows the hamster as it is after into the reaction.
func (p *pet) act(beats []beat, after time.Duration) {
	if p.mood == moodWork {
		x, y := scribble(after)
		p.before.Move(fyne.NewPos(x*p.size.Height, y*p.size.Height))
	}
	var from fyne.Position
	for _, b := range beats {
		to := fyne.NewPos(b.x*p.size.Height, b.y*p.size.Height)
		if after < b.last {
			way := fyne.AnimationEaseInOut(float32(after) / float32(b.last))
			for i, head := range p.heads.Objects {
				setVisible(head, p.looks[i] == b.look)
			}
			p.heads.Move(fyne.NewPos(from.X+(to.X-from.X)*way, from.Y+(to.Y-from.Y)*way))
			return
		}
		after, from = after-b.last, to
	}
}

// rest ends the reaction, if one is on its way.
func (p *pet) rest() {
	if p.acting != nil {
		p.acting.Stop()
		p.acting = nil
	}
	p.heads.Objects[0].Show()
	p.heads.Objects, p.looks = p.heads.Objects[:1], p.looks[:1]
	p.heads.Move(fyne.Position{})
	p.before.Move(fyne.Position{})
	p.heads.Refresh()
}
