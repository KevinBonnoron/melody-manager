package askmelody

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sync"
)

var ErrContext = errors.New("invalid conversation context")

// Only the client retains the continuation. A restart invalidates old conversations.
var conversationKey = sync.OnceValues(func() (cipher.AEAD, error) {
	var key [32]byte
	rand.Read(key[:])
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
})

type history struct {
	Prompts  []string
	Previous string
}

func resume(token string, scope []byte) (history, error) {
	if token == "" {
		return history{}, nil
	}
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return history{}, ErrContext
	}
	key, err := conversationKey()
	if err != nil {
		return history{}, err
	}
	plain, err := key.Open(data[:0], nil, data, scope)
	var h history
	if err != nil || json.Unmarshal(plain, &h) != nil {
		return history{}, ErrContext
	}
	return h, nil
}

func singleRanking(blocks []Block) map[string]any {
	var filters map[string]any
	for _, block := range blocks {
		if rankedTracks(block) {
			if filters != nil {
				return nil
			}
			filters = block.Props
		}
	}
	return filters
}

func (h history) continueRanking(blocks []Block) {
	current := singleRanking(blocks)
	if current == nil || h.Previous == "" {
		return
	}
	for key := range current {
		if key != "order" && key != "limit" {
			return
		}
	}
	var previous answer
	if json.Unmarshal([]byte(h.Previous), &previous) != nil {
		return
	}
	filters := singleRanking(previous.Blocks)
	if filters == nil || filters["order"] == current["order"] {
		return
	}
	for key, value := range filters {
		if _, set := current[key]; !set {
			current[key] = value
		}
	}
}

func (h history) next(scope []byte, prompt string, raw *answer) (string, error) {
	reply, err := json.Marshal(raw)
	if err != nil {
		return "", err
	}
	h.Previous = string(reply)
	if len(h.Prompts) == 4 {
		h.Prompts = h.Prompts[1:]
	}
	h.Prompts = append(h.Prompts, prompt)
	plain, err := json.Marshal(h)
	if err != nil {
		return "", err
	}
	key, err := conversationKey()
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(key.Seal(nil, nil, plain, scope)), nil
}
