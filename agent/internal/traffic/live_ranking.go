package traffic

import (
	"cmp"
	"container/heap"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"homelab-agent/internal/model"
)

// Keep only the visible rows during each poll. Complete accounting below
// this display layer still sees every connection, including zero-byte ones.
type topRows[T any] struct {
	rows    []T
	compare func(a, b T) int
}

func (h topRows[T]) Len() int           { return len(h.rows) }
func (h topRows[T]) Less(i, j int) bool { return h.compare(h.rows[i], h.rows[j]) < 0 }
func (h topRows[T]) Swap(i, j int)      { h.rows[i], h.rows[j] = h.rows[j], h.rows[i] }
func (h *topRows[T]) Push(x any)        { h.rows = append(h.rows, x.(T)) }
func (h *topRows[T]) Pop() any {
	i := h.Len() - 1
	v := h.rows[i]
	h.rows = h.rows[:i]
	return v
}
func (h *topRows[T]) add(row T) {
	if h.Len() < cap(h.rows) {
		h.rows = append(h.rows, row)
		if h.Len() == cap(h.rows) {
			heap.Init(h)
		}
	} else if h.compare(row, h.rows[0]) > 0 {
		h.rows[0] = row
		heap.Fix(h, 0)
	}
}
func (h *topRows[T]) sorted() []T {
	slices.SortFunc(h.rows, func(a, b T) int { return h.compare(b, a) })
	return h.rows
}
func compareFlow(a, b model.MihomoFlow) int {
	return cmp.Or(cmp.Compare(a.DownloadMB+a.UploadMB, b.DownloadMB+b.UploadMB), cmp.Compare(b.ID, a.ID))
}
func CompareDomain(a, b model.MihomoDomainStat) int {
	return cmp.Or(cmp.Compare(a.DownGB+a.UpGB, b.DownGB+b.UpGB), cmp.Compare(a.Connections, b.Connections), cmp.Compare(b.Domain, a.Domain))
}

type LiveConnection struct {
	country  string
	ID       string   `json:"id"`
	Start    string   `json:"start"`
	Upload   uint64   `json:"upload"`
	Download uint64   `json:"download"`
	Chains   []string `json:"chains"`
	Rule     string   `json:"rule"`
	Payload  string   `json:"rulePayload"`
	Metadata struct {
		Network         string         `json:"network"`
		SourcePort      ConnectionPort `json:"sourcePort"`
		SourceIP        string         `json:"sourceIP"`
		Host            string         `json:"host"`
		DestinationIP   string         `json:"destinationIP"`
		DestinationPort ConnectionPort `json:"destinationPort"`
	} `json:"metadata"`
}

type ConnectionSnapshot struct {
	DownloadTotal, UploadTotal, Memory uint64
	Connections                        []LiveConnection
}

// Decode one row at a time, keeping the JSON decoder's scratch buffer small.
// Discard the entire sample on overload, never count a truncated list as real.
const MaxLiveConnections = 32768

func ReadConnections(r io.Reader) (ConnectionSnapshot, error) {
	var s ConnectionSnapshot
	dec := json.NewDecoder(io.LimitReader(r, 32<<20))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return s, errors.New("invalid connection snapshot")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return s, err
		}
		switch key {
		case "connections":
			token, err := dec.Token()
			if err != nil {
				return s, err
			}
			if token == nil {
				continue
			}
			if token != json.Delim('[') {
				return s, errors.New("invalid connection list")
			}
			for dec.More() {
				if len(s.Connections) >= MaxLiveConnections {
					return s, errors.New("connection snapshot too large")
				}
				var c LiveConnection
				if err := dec.Decode(&c); err != nil {
					return s, err
				}
				s.Connections = append(s.Connections, c)
			}
			_, err = dec.Token()
			if err != nil {
				return s, err
			}
		case "downloadTotal":
			err = dec.Decode(&s.DownloadTotal)
		case "uploadTotal":
			err = dec.Decode(&s.UploadTotal)
		case "memory":
			err = dec.Decode(&s.Memory)
		default:
			err = dec.Decode(new(json.RawMessage))
		}
		if err != nil {
			return s, err
		}
	}
	_, err := dec.Token()
	return s, err
}
