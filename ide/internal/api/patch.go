package api

import (
	"bytes"
	"cmp"
	"container/list"
	"encoding/json"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
)

// makePatch is the patch that turns old into new, both JSON objects, or false
// when either is not one or the patch would cost more than half of new. An
// array is patched element by element, comparing their bytes; anything else
// that changed is sent whole.
func makePatch(old, new []byte) (*proto.Patch, bool) {
	var was, now map[string]json.RawMessage
	if json.Unmarshal(old, &was) != nil || json.Unmarshal(new, &now) != nil || was == nil || now == nil {
		return nil, false
	}
	p := &proto.Patch{}
	for name, v := range now {
		before, ok := was[name]
		if ok && bytes.Equal(before, v) {
			continue
		}
		if ok {
			if splices, ok := spliceArrays(before, v); ok {
				if p.Splice == nil {
					p.Splice = map[string][]proto.Splice{}
				}
				p.Splice[name] = splices
				continue
			}
		}
		if p.Set == nil {
			p.Set = map[string]json.RawMessage{}
		}
		p.Set[name] = v
	}
	for name := range was {
		if _, ok := now[name]; !ok {
			p.Unset = append(p.Unset, name)
		}
	}
	size, err := json.Marshal(p)
	if err != nil || len(size) > len(new)/2 {
		return nil, false
	}
	return p, true
}

// spliceArrays is the splices that turn the array old into new, or false when
// either is not an array. It walks both at once: an element of old that new
// no longer has ahead is removed, one of new that old does not have ahead is
// put in, and where both have the other ahead, as when elements moved, the
// old one is removed and the new one put in.
func spliceArrays(old, new json.RawMessage) ([]proto.Splice, bool) {
	var a, b []json.RawMessage
	if json.Unmarshal(old, &a) != nil || json.Unmarshal(new, &b) != nil || a == nil || b == nil {
		return nil, false
	}
	// How many of each element are still ahead in each array.
	aheadA, aheadB := map[string]int{}, map[string]int{}
	for _, e := range a {
		aheadA[string(e)]++
	}
	for _, e := range b {
		aheadB[string(e)]++
	}
	var out []proto.Splice
	var cur *proto.Splice
	edit := func(j int) *proto.Splice {
		if cur == nil {
			out = append(out, proto.Splice{At: j})
			cur = &out[len(out)-1]
		}
		return cur
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && bytes.Equal(a[i], b[j]):
			aheadA[string(a[i])]--
			aheadB[string(b[j])]--
			i, j = i+1, j+1
			cur = nil
		case i < len(a) && (j == len(b) || aheadB[string(a[i])] == 0 || aheadA[string(b[j])] > 0):
			aheadA[string(a[i])]--
			edit(j).Del++
			i++
		default:
			aheadB[string(b[j])]--
			s := edit(j)
			s.Ins = append(s.Ins, b[j])
			j++
		}
	}
	return out, true
}

// maxSent bounds the answers a connection keeps to patch from. One git status
// of 10,000 changes is about 680 KB.
const maxSent = 8 << 20

// maxEarlier bounds the answers the host keeps for devices that reconnect.
const maxEarlier = 16 << 20

// sentAnswers is the last large answer sent for each key, the ones used
// longest ago dropped first past limit, or maxSent when it is 0.
type sentAnswers struct {
	mu    sync.Mutex
	limit int
	all   map[string]*list.Element // of sentAnswer
	order list.List                // front: used last
	size  int
}

// get is the answer kept for key, if any.
func (s *sentAnswers) get(key string) (sentAnswer, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.all[key]
	if !ok {
		return sentAnswer{}, false
	}
	s.order.MoveToFront(e)
	return e.Value.(sentAnswer), true
}

type sentAnswer struct {
	key, digest string
	raw         []byte
}

// swap keeps raw, with its digest, as the answer sent for key, and returns the
// one kept before, if any.
func (s *sentAnswers) swap(key, digest string, raw []byte) sentAnswer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.all == nil {
		s.all = map[string]*list.Element{}
	}
	var was sentAnswer
	if e, ok := s.all[key]; ok {
		was = e.Value.(sentAnswer)
		s.order.Remove(e)
		delete(s.all, key)
		s.size -= len(was.raw)
	}
	limit := cmp.Or(s.limit, maxSent)
	if len(raw) <= limit {
		s.all[key] = s.order.PushFront(sentAnswer{key: key, digest: digest, raw: raw})
		s.size += len(raw)
	}
	for s.size > limit {
		last := s.order.Back()
		old := s.order.Remove(last).(sentAnswer)
		delete(s.all, old.key)
		s.size -= len(old.raw)
	}
	return was
}
