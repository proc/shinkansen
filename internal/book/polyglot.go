// Package book reads Polyglot (.bin) opening books.
package book

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"sync"

	"github.com/notnil/chess"
)

type Entry struct {
	Key    uint64
	Move   uint16
	Weight uint16
	Learn  uint32
}

type Book struct {
	path    string
	entries []Entry
}

var (
	cacheMu sync.Mutex
	cache   = map[string]*Book{}
)

// Open loads a book (cached by path; books are read fully into memory).
func Open(path string) (*Book, error) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if b, ok := cache[path]; ok {
		return b, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data)%16 != 0 {
		return nil, fmt.Errorf("%s: not a polyglot book (size %d)", path, len(data))
	}
	b := &Book{path: path, entries: make([]Entry, len(data)/16)}
	for i := range b.entries {
		o := data[i*16:]
		b.entries[i] = Entry{
			Key:    binary.BigEndian.Uint64(o),
			Move:   binary.BigEndian.Uint16(o[8:]),
			Weight: binary.BigEndian.Uint16(o[10:]),
			Learn:  binary.BigEndian.Uint32(o[12:]),
		}
	}
	cache[path] = b
	return b, nil
}

func (b *Book) Lookup(key uint64) []Entry {
	i := sort.Search(len(b.entries), func(i int) bool { return b.entries[i].Key >= key })
	var out []Entry
	for ; i < len(b.entries) && b.entries[i].Key == key; i++ {
		out = append(out, b.entries[i])
	}
	return out
}

// Hash computes the Polyglot Zobrist key of a position.
func Hash(pos *chess.Position) uint64 {
	var h uint64
	board := pos.Board()
	for sq := chess.A1; sq <= chess.H8; sq++ {
		p := board.Piece(sq)
		if p == chess.NoPiece {
			continue
		}
		var kind int
		switch p.Type() {
		case chess.Pawn:
			kind = 0
		case chess.Knight:
			kind = 2
		case chess.Bishop:
			kind = 4
		case chess.Rook:
			kind = 6
		case chess.Queen:
			kind = 8
		case chess.King:
			kind = 10
		}
		if p.Color() == chess.White {
			kind++
		}
		h ^= polyglotRandom[64*kind+8*int(sq.Rank())+int(sq.File())]
	}
	cr := pos.CastleRights()
	if cr.CanCastle(chess.White, chess.KingSide) {
		h ^= polyglotRandom[768]
	}
	if cr.CanCastle(chess.White, chess.QueenSide) {
		h ^= polyglotRandom[769]
	}
	if cr.CanCastle(chess.Black, chess.KingSide) {
		h ^= polyglotRandom[770]
	}
	if cr.CanCastle(chess.Black, chess.QueenSide) {
		h ^= polyglotRandom[771]
	}
	// En passant counts only if a pawn of the side to move can capture.
	if ep := pos.EnPassantSquare(); ep != chess.NoSquare {
		f := int(ep.File())
		var rank chess.Rank
		var pawn chess.Piece
		if pos.Turn() == chess.White {
			rank, pawn = chess.Rank5, chess.WhitePawn
		} else {
			rank, pawn = chess.Rank4, chess.BlackPawn
		}
		for _, df := range []int{-1, 1} {
			nf := f + df
			if nf < 0 || nf > 7 {
				continue
			}
			if board.Piece(chess.NewSquare(chess.File(nf), rank)) == pawn {
				h ^= polyglotRandom[772+f]
				break
			}
		}
	}
	if pos.Turn() == chess.White {
		h ^= polyglotRandom[780]
	}
	return h
}

// DecodeMove converts a polyglot move to UCI, translating castling from the
// king-takes-rook encoding to standard e1g1-style notation.
func DecodeMove(pos *chess.Position, m uint16) string {
	toF, toR := int(m&7), int((m>>3)&7)
	fromF, fromR := int((m>>6)&7), int((m>>9)&7)
	promo := int((m >> 12) & 7)
	from := chess.NewSquare(chess.File(fromF), chess.Rank(fromR))
	if pos.Board().Piece(from).Type() == chess.King && fromF == 4 && toR == fromR {
		if toF == 7 {
			toF = 6
		} else if toF == 0 {
			toF = 2
		}
	}
	s := string(rune('a'+fromF)) + string(rune('1'+fromR)) + string(rune('a'+toF)) + string(rune('1'+toR))
	if promo > 0 {
		s += string(" nbrq"[promo])
	}
	return s
}

var ErrNoMove = errors.New("no book move")

// Pick chooses a move from the given books in order; the first book with a
// qualifying entry wins.
func Pick(paths []string, pos *chess.Position, minWeight int, selection string) (string, error) {
	key := Hash(pos)
	for _, p := range paths {
		b, err := Open(p)
		if err != nil {
			return "", err
		}
		var es []Entry
		for _, e := range b.Lookup(key) {
			if int(e.Weight) >= minWeight {
				es = append(es, e)
			}
		}
		if len(es) == 0 {
			continue
		}
		var chosen Entry
		switch selection {
		case "best_move":
			chosen = es[0]
			for _, e := range es {
				if e.Weight > chosen.Weight {
					chosen = e
				}
			}
		case "uniform_random":
			chosen = es[rand.Intn(len(es))]
		default: // weighted_random
			total := 0
			for _, e := range es {
				total += int(e.Weight)
			}
			if total == 0 {
				chosen = es[rand.Intn(len(es))]
				break
			}
			r := rand.Intn(total)
			for _, e := range es {
				r -= int(e.Weight)
				if r < 0 {
					chosen = e
					break
				}
			}
		}
		return DecodeMove(pos, chosen.Move), nil
	}
	return "", ErrNoMove
}
