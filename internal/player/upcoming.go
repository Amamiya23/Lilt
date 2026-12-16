package player

import "slices"

// RemoveUpcoming removes queue index i only if it is still pending. The
// returned one-shot undo belongs to this queue and leaves playback alone.
func (p *Player) RemoveUpcoming(i int) func() {
	pos := slices.Index(p.order, i)
	if pos <= p.at || pos < 0 {
		return nil
	}
	track, session := p.queue[i], p.queueSession
	p.Remove(i)
	return func() {
		if session != p.queueSession || pos < 0 {
			return
		}
		// Restore both orders independently. In shuffle, even the current
		// track's queue index can move while its play position stays put.
		index := min(i, len(p.queue))
		slot := min(max(pos, p.at+1), len(p.order))
		pos = -1
		order := slices.Clone(p.order)
		for k, v := range order {
			if v >= index {
				order[k]++
			}
		}
		p.order = slices.Insert(order, slot, index)
		p.queue = slices.Insert(slices.Clone(p.queue), index, track)
		if p.radioIDs != nil {
			p.radioIDs[track.ID]++
		}
		p.markQueueChanged()
		p.sync()
	}
}

// MoveUpcoming moves one pending track before another play-order position.
// The current track, playback history and original queue remain unchanged.
func (p *Player) MoveUpcoming(from, before int) {
	if from <= p.at || from >= len(p.order) || before <= p.at || before > len(p.order) || from == before || from+1 == before {
		return
	}
	order := slices.Clone(p.order)
	track := order[from]
	if from < before {
		copy(order[from:before-1], order[from+1:before])
		before--
	} else {
		copy(order[before+1:from+1], order[before:from])
	}
	order[before] = track
	p.order = order
	p.markQueueChanged()
	p.sync()
}
