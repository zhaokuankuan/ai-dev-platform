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
	chatSubs map[uint64]map[chan string]struct{}
	listSubs map[chan string]struct{}
}

func NewHub() *Hub {
	return &Hub{
		chatSubs: make(map[uint64]map[chan string]struct{}),
		listSubs: make(map[chan string]struct{}),
	}
}

func (h *Hub) SubscribeChat(chatID uint64) (chan string, func()) {
	ch := make(chan string, 64)
	h.mu.Lock()
	if h.chatSubs[chatID] == nil {
		h.chatSubs[chatID] = make(map[chan string]struct{})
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

func (h *Hub) SubscribeList() (chan string, func()) {
	ch := make(chan string, 64)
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
	b, _ := json.Marshal(ev)
	payload := string(b)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.chatSubs[chatID] {
		select {
		case ch <- payload:
		default:
		}
	}
}

func (h *Hub) PublishList(ev Event) {
	b, _ := json.Marshal(ev)
	payload := string(b)
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.listSubs {
		select {
		case ch <- payload:
		default:
		}
	}
}
