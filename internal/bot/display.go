package bot

import "strings"

const startFEN = "rnbqkbnr/pppppppp/8/8/8/8/PPPPPPPP/RNBQKBNR w KQkq - 0 1"

// displayPosition replays a game for the panel only, for variants the move
// generator cannot play (g.board is nil) but whose moves move pieces the
// usual way. It trusts lichess that the moves are legal. Atomic (captures
// explode) and crazyhouse (drops) are left out. The FEN has the pieces and
// the side to move, nothing else; whiteTook and blackTook are as in GameView.
func displayPosition(variant, initial string, moves []string) (fen, whiteTook, blackTook string, ok bool) {
	switch variant {
	case "chess960", "kingOfTheHill", "threeCheck", "antichess", "horde", "racingKings":
	default:
		return "", "", "", false
	}
	if initial == "" || initial == "startpos" {
		initial = startFEN
	}
	f := strings.Fields(initial)
	if len(f) == 0 {
		return "", "", "", false
	}
	whiteToMove := len(f) < 2 || f[1] == "w"
	var b [8][8]byte // rank, file; 0 = empty
	rows := strings.Split(f[0], "/")
	if len(rows) != 8 {
		return "", "", "", false
	}
	for i, row := range rows {
		file := 0
		for _, c := range []byte(row) {
			if c >= '1' && c <= '8' {
				file += int(c - '0')
				continue
			}
			if file > 7 {
				return "", "", "", false
			}
			b[7-i][file] = c
			file++
		}
	}
	isWhite := func(p byte) bool { return p < 'a' }
	lower := func(p byte) byte { return p | 0x20 }
	taken := map[bool]map[byte]int{true: {}, false: {}} // by white?

	for _, m := range moves {
		if len(m) < 4 || len(m) > 5 {
			return "", "", "", false
		}
		for i, c := range []byte(m[:4]) {
			if i%2 == 0 && (c < 'a' || c > 'h') || i%2 == 1 && (c < '1' || c > '8') {
				return "", "", "", false
			}
		}
		ff, fr, tf, tr := int(m[0]-'a'), int(m[1]-'1'), int(m[2]-'a'), int(m[3]-'1')
		p, dst := b[fr][ff], b[tr][tf]
		if p == 0 {
			return "", "", "", false
		}
		white := isWhite(p)
		ownRook := dst != 0 && isWhite(dst) == white && lower(dst) == 'r'
		b[fr][ff] = 0
		if lower(p) == 'k' && (ownRook || fr == tr && (tf-ff == 2 || ff-tf == 2)) {
			// Castling: the king onto its own rook (chess960), or e1g1. The
			// two can trade squares, so lift both before setting them down.
			rookFrom, kingTo, rookTo := 0, 2, 3
			if tf > ff {
				rookFrom, kingTo, rookTo = 7, 6, 5
			}
			if ownRook {
				rookFrom = tf
			}
			rook := b[fr][rookFrom]
			b[fr][rookFrom] = 0
			b[fr][kingTo], b[fr][rookTo] = p, rook
			whiteToMove = !whiteToMove
			continue
		}
		if lower(p) == 'p' && ff != tf && dst == 0 { // en passant
			dst, b[fr][tf] = b[fr][tf], 0
		}
		if dst != 0 {
			taken[white][lower(dst)]++
		}
		if len(m) == 5 {
			if p = m[4]; white {
				p -= 'a' - 'A'
			}
		}
		b[tr][tf] = p
		whiteToMove = !whiteToMove
	}

	var s strings.Builder
	for r := 7; r >= 0; r-- {
		empty := 0
		flush := func() {
			if empty > 0 {
				s.WriteByte('0' + byte(empty))
				empty = 0
			}
		}
		for _, p := range b[r] {
			if p == 0 {
				empty++
				continue
			}
			flush()
			s.WriteByte(p)
		}
		flush()
		if r > 0 {
			s.WriteByte('/')
		}
	}
	if whiteToMove {
		s.WriteString(" w - - 0 1")
	} else {
		s.WriteString(" b - - 0 1")
	}
	list := func(white bool) string {
		var l strings.Builder
		for _, t := range "kqrbnp" { // kings can be taken in antichess
			l.WriteString(strings.Repeat(string(t), taken[white][byte(t)]))
		}
		return l.String()
	}
	return s.String(), list(true), list(false), true
}
