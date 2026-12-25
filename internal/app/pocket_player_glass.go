package app

// Ease into the same material from either direction. Restrict refraction
// to the short part of the transition, never the full queue or cover.
func (p *pocketState) playerGlassWeight() float32 {
	if p.motion.kind != "morph" {
		if p.mini {
			return 1
		}
		return 0
	}
	shape := p.motion.shape
	if shape.before.face != facePlayer && shape.after.face != facePlayer {
		return 0
	}
	if shape.height < pocketMiniHeight {
		return unitPocket((shape.height - shelfBarHeight) / (pocketMiniHeight - shelfBarHeight))
	}
	return unitPocket(2 - shape.height/pocketMiniHeight)
}
