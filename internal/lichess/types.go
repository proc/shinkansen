package lichess

import (
	"encoding/json"
	"strings"
)

type Perf struct {
	Rating int  `json:"rating"`
	Games  int  `json:"games"`
	Prov   bool `json:"prov"`
}

type User struct {
	ID           string          `json:"id"`
	Username     string          `json:"username"`
	Title        string          `json:"title"`
	Online       bool            `json:"online"`
	Disabled     bool            `json:"disabled"`
	TOSViolation bool            `json:"tosViolation"`
	Perfs        map[string]Perf `json:"perfs"`
	Count        struct {
		All int `json:"all"`
	} `json:"count"`
}

func (u *User) IsBot() bool { return u.Title == "BOT" }

type Variant struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Short string `json:"short"`
}

// UnmarshalJSON accepts the usual object and also a bare variant key, which
// some endpoints send.
func (v *Variant) UnmarshalJSON(data []byte) error {
	var key string
	if json.Unmarshal(data, &key) == nil {
		*v = Variant{Key: key}
		return nil
	}
	type plain Variant
	return json.Unmarshal(data, (*plain)(v))
}

type Challenger struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Rating      int    `json:"rating"`
	Provisional bool   `json:"provisional"`
	Online      bool   `json:"online"`
}

type TimeControl struct {
	Type        string `json:"type"` // clock|correspondence|unlimited
	Limit       int    `json:"limit"`
	Increment   int    `json:"increment"`
	Show        string `json:"show"`
	DaysPerTurn int    `json:"daysPerTurn"`
}

type Challenge struct {
	ID               string      `json:"id"`
	URL              string      `json:"url"`
	Status           string      `json:"status"`
	Challenger       *Challenger `json:"challenger"`
	DestUser         *Challenger `json:"destUser"`
	Variant          Variant     `json:"variant"`
	Rated            bool        `json:"rated"`
	Speed            string      `json:"speed"`
	TimeControl      TimeControl `json:"timeControl"`
	Color            string      `json:"color"`
	Direction        string      `json:"direction"`
	DeclineReason    string      `json:"declineReason"`
	DeclineReasonKey string      `json:"declineReasonKey"`
	Perf             struct {
		Name string `json:"name"`
	} `json:"perf"`
}

func (c *Challenge) ChallengerName() string {
	if c.Challenger == nil {
		return "?"
	}
	return c.Challenger.Name
}

func (c *Challenge) IsFromBot() bool { return c.Challenger != nil && c.Challenger.Title == "BOT" }

func (c *Challenge) Mode() string {
	if c.Rated {
		return "rated"
	}
	return "casual"
}

type GameEventInfo struct {
	ID          string  `json:"id"`
	GameID      string  `json:"gameId"`
	FullID      string  `json:"fullId"`
	Color       string  `json:"color"`
	FEN         string  `json:"fen"`
	HasMoved    bool    `json:"hasMoved"`
	IsMyTurn    bool    `json:"isMyTurn"`
	LastMove    string  `json:"lastMove"`
	Rated       bool    `json:"rated"`
	Speed       string  `json:"speed"`
	SecondsLeft int     `json:"secondsLeft"`
	Source      string  `json:"source"`
	Variant     Variant `json:"variant"`
	Status      struct {
		Name string `json:"name"`
	} `json:"status"`
	Winner   string `json:"winner"`
	Opponent struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Rating   int    `json:"rating"`
		AI       int    `json:"ai"`
	} `json:"opponent"`
}

func (g GameEventInfo) GameIDOrID() string {
	if g.GameID != "" {
		return g.GameID
	}
	return g.ID
}

// Event is one line of /api/stream/event.
type Event struct {
	Type      string         `json:"type"`
	Game      *GameEventInfo `json:"game"`
	Challenge *Challenge     `json:"challenge"`
}

type Player struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Rating      int    `json:"rating"`
	Provisional bool   `json:"provisional"`
	AILevel     int    `json:"aiLevel"`
}

// PlainName is the name without the title (shown separately in the panel).
func (p Player) PlainName() string {
	if p.AILevel > 0 {
		return "AI level " + itoa(p.AILevel)
	}
	return p.Name
}

func (p Player) DisplayName() string {
	if p.AILevel > 0 {
		return "AI level " + itoa(p.AILevel)
	}
	if p.Title != "" {
		return p.Title + " " + p.Name
	}
	return p.Name
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

type GameState struct {
	Type      string `json:"type"`
	Moves     string `json:"moves"`
	WTime     int64  `json:"wtime"` // ms
	BTime     int64  `json:"btime"`
	WInc      int64  `json:"winc"`
	BInc      int64  `json:"binc"`
	Status    string `json:"status"`
	Winner    string `json:"winner"`
	WDraw     bool   `json:"wdraw"`
	BDraw     bool   `json:"bdraw"`
	WTakeback bool   `json:"wtakeback"`
	BTakeback bool   `json:"btakeback"`
}

func (s *GameState) MoveList() []string {
	if strings.TrimSpace(s.Moves) == "" {
		return nil
	}
	return strings.Fields(s.Moves)
}

// IsOver reports whether the status is terminal.
func (s *GameState) IsOver() bool {
	switch s.Status {
	case "", "created", "started":
		return false
	}
	return true
}

type GameFull struct {
	Type        string  `json:"type"`
	ID          string  `json:"id"`
	Variant     Variant `json:"variant"`
	Speed       string  `json:"speed"`
	Rated       bool    `json:"rated"`
	CreatedAt   int64   `json:"createdAt"`
	White       Player  `json:"white"`
	Black       Player  `json:"black"`
	InitialFEN  string  `json:"initialFen"`
	DaysPerTurn int     `json:"daysPerTurn"`
	Clock       *struct {
		Initial   int64 `json:"initial"`
		Increment int64 `json:"increment"`
	} `json:"clock"`
	Perf struct {
		Name string `json:"name"`
	} `json:"perf"`
	State GameState `json:"state"`
}

type ChatLine struct {
	Type     string `json:"type"`
	Room     string `json:"room"`
	Username string `json:"username"`
	Text     string `json:"text"`
}

func ParseGameStreamLine(b []byte) (string, any, error) {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return "", nil, err
	}
	switch head.Type {
	case "gameFull":
		var g GameFull
		err := json.Unmarshal(b, &g)
		return head.Type, &g, err
	case "gameState":
		var s GameState
		err := json.Unmarshal(b, &s)
		return head.Type, &s, err
	case "chatLine":
		var c ChatLine
		err := json.Unmarshal(b, &c)
		return head.Type, &c, err
	case "opponentGone":
		var o struct {
			Gone              bool `json:"gone"`
			ClaimWinInSeconds int  `json:"claimWinInSeconds"`
		}
		err := json.Unmarshal(b, &o)
		return head.Type, &o, err
	}
	return head.Type, nil, nil
}
