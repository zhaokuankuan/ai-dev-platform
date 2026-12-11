package smartchat

import (
	"encoding/json"
	"sync"
)

type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type Hub struct {
	mu       sync.RWMutex
	chatSubs map[uint64]map[chan Event]struct{}
	listSubs map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{
		chatSubs: make(map[uint64]map[chan Event]struct{}),
		listSubs: make(map[chan Event]struct{}),
	}
}

func (h *Hub) SubscribeChat(chatID uint64) (chan Event, func()) {
	ch := make(chan Event, 512)
	h.mu.Lock()
	if h.chatSubs[chatID] == nil {
		h.chatSubs[chatID] = make(map[chan Event]struct{})
	}
	h.chatSubs[chatID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.chatSubs[chatID], ch)
		if len(h.chatSubs[chatID]) == 0 {
			delete(h.chatSubs, chatID)
		}
		h.mu.Unlock()
		close(ch)
	}
}

func (h *Hub) SubscribeList() (chan Event, func()) {
	ch := make(chan Event, 256)
	h.mu.Lock()
	h.listSubs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.listSubs, ch)
		h.mu.Unlock()
		close(ch)
	}
}

func (h *Hub) PublishChat(chatID uint64, ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.chatSubs[chatID] {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *Hub) PublishList(ev Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.listSubs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func MarshalEventData(ev Event) string {
	b, _ := json.Marshal(ev.Data)
	if len(b) == 0 {
		return "{}"
	}
	return string(b)
}
