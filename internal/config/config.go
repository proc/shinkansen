// Package config defines the per-bot configuration. The YAML layout mirrors
// lichess-bot's config.yml so an existing config can be pasted in directly;
// a few extra top-level keys (name, auto_start) are specific to this harness.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Name      string `yaml:"name" json:"name"`
	AutoStart bool   `yaml:"auto_start" json:"auto_start"`

	Token string `yaml:"token" json:"token"`
	URL   string `yaml:"url" json:"url"`

	Engine EngineConfig `yaml:"engine" json:"engine"`

	AbortTime         int  `yaml:"abort_time" json:"abort_time"`                   // seconds
	FakeThinkTime     bool `yaml:"fake_think_time" json:"fake_think_time"`         //
	RateLimitingDelay int  `yaml:"rate_limiting_delay" json:"rate_limiting_delay"` // ms
	// MovePacing (ms, 0 = off): once lichess has held two of our moves in a
	// row in a game (it holds a bot's move requests to a 300 ms grid after a
	// burst of fast moves), and until its allowance has had time to refill, each
	// move is timed to reach lichess no sooner than this long after the
	// previous one. Sending just off the grid keeps
	// lichess's allowance from running dry, so another request no longer
	// pushes a move to the next slot (600 ms or more).
	MovePacing              int    `yaml:"move_pacing" json:"move_pacing"`
	MoveOverhead            int    `yaml:"move_overhead" json:"move_overhead"` // ms
	MaxTakebacksAccepted    int    `yaml:"max_takebacks_accepted" json:"max_takebacks_accepted"`
	QuitAfterAllGamesFinish bool   `yaml:"quit_after_all_games_finish" json:"quit_after_all_games_finish"`
	PGNDirectory            string `yaml:"pgn_directory" json:"pgn_directory"`
	PGNFileGrouping         string `yaml:"pgn_file_grouping" json:"pgn_file_grouping"` // game|opponent|all
	// LogGames keeps a report of every finished game (what a loss report
	// holds, compact, for wins and draws too) and a PGN of them all.
	LogGames bool `yaml:"log_games" json:"log_games"`

	Correspondence CorrespondenceConfig `yaml:"correspondence" json:"correspondence"`
	Challenge      ChallengeConfig      `yaml:"challenge" json:"challenge"`
	Greeting       GreetingConfig       `yaml:"greeting" json:"greeting"`
	Matchmaking    MatchmakingConfig    `yaml:"matchmaking" json:"matchmaking"`
	// Tournaments is specific to this harness (lichess-bot has no such key).
	Tournaments TournamentConfig `yaml:"tournaments" json:"tournaments"`
}

// TournamentConfig makes the bot join its teams' Arena tournaments. Lichess
// lets a bot into an arena only when its creator allowed bots, and joining
// needs a token with the tournament:write scope.
type TournamentConfig struct {
	AutoJoin bool `yaml:"auto_join" json:"auto_join"`
	// Teams limits auto-join to these lichess team ids; empty means every
	// team the bot's account is a member of, looked up from lichess.
	Teams       []string `yaml:"teams" json:"teams"`
	CheckPeriod int      `yaml:"check_period" json:"check_period"` // seconds
	// JoinStarted also joins arenas already under way.
	JoinStarted bool `yaml:"join_started" json:"join_started"`
	// JoinWithin joins only arenas starting within this many minutes, so
	// the bot neither queries nor joins arenas days ahead. 0 = no limit.
	JoinWithin int `yaml:"join_within" json:"join_within"`
	// JoinEmptyTeams lists team ids whose arenas the bot joins even when
	// no one else has yet, e.g. [active-bot-arena]. An empty arena of any
	// other team is left until a player joins it.
	JoinEmptyTeams []string `yaml:"join_empty_teams" json:"join_empty_teams"`
	// Variants limits auto-join to arenas of these variants, e.g.
	// [standard, chess960]. Empty = any variant (match_challenge_settings
	// may still narrow it to challenge.variants).
	Variants []string `yaml:"variants" json:"variants"`
	// MatchChallengeSettings joins only arenas this bot would accept as a
	// challenge: variant, speed, mode and the base/increment limits.
	MatchChallengeSettings bool `yaml:"match_challenge_settings" json:"match_challenge_settings"`
	// WithdrawOnStop leaves joined arenas when the bot stops, so lichess
	// does not pair it while it is away.
	WithdrawOnStop bool `yaml:"withdraw_on_stop" json:"withdraw_on_stop"`
}

type EngineConfig struct {
	Dir           string         `yaml:"dir" json:"dir"`
	Name          string         `yaml:"name" json:"name"`
	WorkingDir    string         `yaml:"working_dir" json:"working_dir"`
	Protocol      string         `yaml:"protocol" json:"protocol"` // uci|xboard|homemade
	EngineOptions map[string]any `yaml:"engine_options" json:"engine_options"`
	SilenceStderr bool           `yaml:"silence_stderr" json:"silence_stderr"`
	Ponder        bool           `yaml:"ponder" json:"ponder"`

	UCIOptions       map[string]any `yaml:"uci_options" json:"uci_options"`
	XBoardOptions    map[string]any `yaml:"xboard_options" json:"xboard_options"`
	UCIGoCommands    GoCommands     `yaml:"uci_go_commands" json:"uci_go_commands"`
	XBoardGoCommands GoCommands     `yaml:"xboard_go_commands" json:"xboard_go_commands"`
	HomemadeOptions  map[string]any `yaml:"homemade_options" json:"homemade_options"`

	Polyglot     PolyglotConfig     `yaml:"polyglot" json:"polyglot"`
	DrawOrResign DrawOrResignConfig `yaml:"draw_or_resign" json:"draw_or_resign"`
	OnlineMoves  OnlineMovesConfig  `yaml:"online_moves" json:"online_moves"`
}

// GoCommands overrides the clock-based search limits.
type GoCommands struct {
	Nodes    int `yaml:"nodes" json:"nodes"`
	Depth    int `yaml:"depth" json:"depth"`
	MoveTime int `yaml:"movetime" json:"movetime"` // ms
}

type PolyglotConfig struct {
	Enabled   bool                `yaml:"enabled" json:"enabled"`
	Book      map[string][]string `yaml:"book" json:"book"` // variant -> files
	MinWeight int                 `yaml:"min_weight" json:"min_weight"`
	Selection string              `yaml:"selection" json:"selection"` // weighted_random|uniform_random|best_move
	MaxDepth  int                 `yaml:"max_depth" json:"max_depth"` // in full moves
}

type DrawOrResignConfig struct {
	ResignEnabled         bool `yaml:"resign_enabled" json:"resign_enabled"`
	ResignScore           int  `yaml:"resign_score" json:"resign_score"`
	ResignForEGTBMinusTwo bool `yaml:"resign_for_egtb_minus_two" json:"resign_for_egtb_minus_two"`
	ResignMoves           int  `yaml:"resign_moves" json:"resign_moves"`
	OfferDrawEnabled      bool `yaml:"offer_draw_enabled" json:"offer_draw_enabled"`
	OfferDrawScore        int  `yaml:"offer_draw_score" json:"offer_draw_score"`
	OfferDrawForEGTBZero  bool `yaml:"offer_draw_for_egtb_zero" json:"offer_draw_for_egtb_zero"`
	OfferDrawMoves        int  `yaml:"offer_draw_moves" json:"offer_draw_moves"`
	OfferDrawPieces       int  `yaml:"offer_draw_pieces" json:"offer_draw_pieces"`
}

type OnlineMovesConfig struct {
	MaxOutOfBookMoves      int                   `yaml:"max_out_of_book_moves" json:"max_out_of_book_moves"`
	MaxRetries             int                   `yaml:"max_retries" json:"max_retries"`
	MaxDepth               int                   `yaml:"max_depth" json:"max_depth"`
	ChessDB                ChessDBConfig         `yaml:"chessdb_book" json:"chessdb_book"`
	LichessCloudAnalysis   CloudAnalysisConfig   `yaml:"lichess_cloud_analysis" json:"lichess_cloud_analysis"`
	LichessOpeningExplorer OpeningExplorerConfig `yaml:"lichess_opening_explorer" json:"lichess_opening_explorer"`
	OnlineEGTB             OnlineEGTBConfig      `yaml:"online_egtb" json:"online_egtb"`
}

type ChessDBConfig struct {
	Enabled     bool   `yaml:"enabled" json:"enabled"`
	MinTime     int    `yaml:"min_time" json:"min_time"`         // seconds
	MoveQuality string `yaml:"move_quality" json:"move_quality"` // best|good|all
	MinDepth    int    `yaml:"min_depth" json:"min_depth"`
}

type CloudAnalysisConfig struct {
	Enabled            bool   `yaml:"enabled" json:"enabled"`
	MinTime            int    `yaml:"min_time" json:"min_time"`
	MoveQuality        string `yaml:"move_quality" json:"move_quality"` // best|good
	MaxScoreDifference int    `yaml:"max_score_difference" json:"max_score_difference"`
	MinDepth           int    `yaml:"min_depth" json:"min_depth"`
	MinKnodes          int    `yaml:"min_knodes" json:"min_knodes"`
}

type OpeningExplorerConfig struct {
	Enabled    bool   `yaml:"enabled" json:"enabled"`
	MinTime    int    `yaml:"min_time" json:"min_time"`
	Source     string `yaml:"source" json:"source"` // lichess|masters|player
	PlayerName string `yaml:"player_name" json:"player_name"`
	Sort       string `yaml:"sort" json:"sort"` // winrate|games_played
	MinGames   int    `yaml:"min_games" json:"min_games"`
}

type OnlineEGTBConfig struct {
	Enabled     bool   `yaml:"enabled" json:"enabled"`
	MinTime     int    `yaml:"min_time" json:"min_time"`
	MaxPieces   int    `yaml:"max_pieces" json:"max_pieces"`
	Source      string `yaml:"source" json:"source"`             // lichess|chessdb
	MoveQuality string `yaml:"move_quality" json:"move_quality"` // best|suggest
}

type CorrespondenceConfig struct {
	MoveTime       int  `yaml:"move_time" json:"move_time"`             // seconds
	CheckinPeriod  int  `yaml:"checkin_period" json:"checkin_period"`   // seconds
	DisconnectTime int  `yaml:"disconnect_time" json:"disconnect_time"` // seconds
	Ponder         bool `yaml:"ponder" json:"ponder"`
}

type ChallengeConfig struct {
	Concurrency                 int      `yaml:"concurrency" json:"concurrency"`
	SortBy                      string   `yaml:"sort_by" json:"sort_by"`       // best|first
	Preference                  string   `yaml:"preference" json:"preference"` // none|human|bot
	AcceptBot                   bool     `yaml:"accept_bot" json:"accept_bot"`
	OnlyBot                     bool     `yaml:"only_bot" json:"only_bot"`
	MaxIncrement                int      `yaml:"max_increment" json:"max_increment"`
	MinIncrement                int      `yaml:"min_increment" json:"min_increment"`
	MaxBase                     int      `yaml:"max_base" json:"max_base"`
	MinBase                     int      `yaml:"min_base" json:"min_base"`
	MaxDays                     int      `yaml:"max_days" json:"max_days"`
	MinDays                     int      `yaml:"min_days" json:"min_days"`
	Variants                    []string `yaml:"variants" json:"variants"`
	TimeControls                []string `yaml:"time_controls" json:"time_controls"`
	Modes                       []string `yaml:"modes" json:"modes"`
	BlockList                   []string `yaml:"block_list" json:"block_list"`
	AllowList                   []string `yaml:"allow_list" json:"allow_list"`
	RecentBotChallengeAge       int      `yaml:"recent_bot_challenge_age" json:"recent_bot_challenge_age"` // seconds
	MaxRecentBotChallenges      int      `yaml:"max_recent_bot_challenges" json:"max_recent_bot_challenges"`
	BulletRequiresIncrement     bool     `yaml:"bullet_requires_increment" json:"bullet_requires_increment"`
	MaxSimultaneousGamesPerUser int      `yaml:"max_simultaneous_games_per_user" json:"max_simultaneous_games_per_user"`
	// Elo range for challengers, in the challenge's own perf (blitz, atomic,
	// ...). 0 = no limit. Specific to this harness (not in lichess-bot).
	MinRating        int `yaml:"min_rating" json:"min_rating"`
	MaxRating        int `yaml:"max_rating" json:"max_rating"`
	RatingDifference int `yaml:"rating_difference" json:"rating_difference"` // max distance from the bot's own rating
}

// GreetingConfig holds what the bot says in a game's chat. Each greeting
// may be several messages, sent one after the other in the order given.
type GreetingConfig struct {
	Hello             Messages `yaml:"hello" json:"hello"`
	Goodbye           Messages `yaml:"goodbye" json:"goodbye"`
	HelloSpectators   Messages `yaml:"hello_spectators" json:"hello_spectators"`
	GoodbyeSpectators Messages `yaml:"goodbye_spectators" json:"goodbye_spectators"`
}

// Messages is one or more messages to send in order. In YAML and JSON it
// is read from a single string, as lichess-bot writes a greeting, or a list.
type Messages []string

// tidy drops blank messages and the space around the others.
func tidy(in []string) Messages {
	out := Messages{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (m *Messages) UnmarshalYAML(n *yaml.Node) error {
	var list []string
	if n.Kind == yaml.SequenceNode {
		if err := n.Decode(&list); err != nil {
			return err
		}
	} else {
		var one string
		if err := n.Decode(&one); err != nil {
			return err
		}
		list = []string{one}
	}
	*m = tidy(list)
	return nil
}

// MarshalYAML writes a single message as lichess-bot does, as a string.
func (m Messages) MarshalYAML() (any, error) {
	switch len(m) {
	case 0:
		return "", nil
	case 1:
		return m[0], nil
	}
	return []string(m), nil
}

func (m *Messages) UnmarshalJSON(b []byte) error {
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		var one string
		if err := json.Unmarshal(b, &one); err != nil {
			return errors.New("a greeting is a message or a list of messages")
		}
		list = []string{one}
	}
	*m = tidy(list)
	return nil
}

func (m Messages) MarshalJSON() ([]byte, error) {
	return json.Marshal(append([]string{}, m...))
}

type MatchmakingConfig struct {
	AllowMatchmaking bool   `yaml:"allow_matchmaking" json:"allow_matchmaking"`
	AllowDuringGames bool   `yaml:"allow_during_games" json:"allow_during_games"`
	ChallengeVariant string `yaml:"challenge_variant" json:"challenge_variant"`
	// RandomVariants limits challenge_variant "random" to these variants,
	// e.g. [standard, chess960]. Empty = any variant the bot accepts.
	// Specific to this harness (not in lichess-bot).
	RandomVariants            []string `yaml:"random_variants" json:"random_variants"`
	ChallengeTimeout          int      `yaml:"challenge_timeout" json:"challenge_timeout"` // minutes of idleness
	ChallengeInitialTime      []int    `yaml:"challenge_initial_time" json:"challenge_initial_time"`
	ChallengeIncrement        []int    `yaml:"challenge_increment" json:"challenge_increment"`
	ChallengeDays             []int    `yaml:"challenge_days" json:"challenge_days"`
	OpponentMinRating         int      `yaml:"opponent_min_rating" json:"opponent_min_rating"`
	OpponentMaxRating         int      `yaml:"opponent_max_rating" json:"opponent_max_rating"`
	OpponentRatingDifference  int      `yaml:"opponent_rating_difference" json:"opponent_rating_difference"`
	RatingPreference          string   `yaml:"rating_preference" json:"rating_preference"` // none|high|low
	OpponentAllowTOSViolation bool     `yaml:"opponent_allow_tos_violation" json:"opponent_allow_tos_violation"`
	ChallengeMode             string   `yaml:"challenge_mode" json:"challenge_mode"`     // casual|rated|random
	ChallengeFilter           string   `yaml:"challenge_filter" json:"challenge_filter"` // none|coarse|fine
	BlockList                 []string `yaml:"block_list" json:"block_list"`
	IncludeChallengeBlockList bool     `yaml:"include_challenge_block_list" json:"include_challenge_block_list"`
}

// Default returns a config populated with lichess-bot's documented defaults.
func Default() *Config {
	return &Config{
		URL: "https://lichess.org/",
		Engine: EngineConfig{
			Dir:      "./engines",
			Name:     "stockfish",
			Protocol: "uci",
			Ponder:   true,
			UCIOptions: map[string]any{
				"Threads":       1,
				"Hash":          256,
				"Move Overhead": 100,
			},
			Polyglot: PolyglotConfig{
				Book:      map[string][]string{"standard": {}},
				MinWeight: 1,
				Selection: "weighted_random",
				MaxDepth:  20,
			},
			DrawOrResign: DrawOrResignConfig{
				ResignScore:           -1000,
				ResignMoves:           3,
				OfferDrawScore:        0,
				OfferDrawMoves:        10,
				OfferDrawPieces:       10,
				ResignForEGTBMinusTwo: true,
				OfferDrawForEGTBZero:  true,
			},
			OnlineMoves: OnlineMovesConfig{
				MaxOutOfBookMoves: 10,
				MaxRetries:        2,
				MaxDepth:          1000,
				ChessDB:           ChessDBConfig{MinTime: 20, MoveQuality: "good", MinDepth: 20},
				LichessCloudAnalysis: CloudAnalysisConfig{
					MinTime: 20, MoveQuality: "best", MaxScoreDifference: 50, MinDepth: 20, MinKnodes: 0,
				},
				LichessOpeningExplorer: OpeningExplorerConfig{
					MinTime: 20, Source: "masters", Sort: "winrate", MinGames: 10,
				},
				OnlineEGTB: OnlineEGTBConfig{MinTime: 20, MaxPieces: 7, Source: "lichess", MoveQuality: "best"},
			},
		},
		AbortTime:            30,
		FakeThinkTime:        false,
		RateLimitingDelay:    0,
		MovePacing:           310,
		MoveOverhead:         2000,
		MaxTakebacksAccepted: 0,
		PGNFileGrouping:      "game",
		LogGames:             true,
		Correspondence: CorrespondenceConfig{
			MoveTime: 60, CheckinPeriod: 300, DisconnectTime: 150, Ponder: false,
		},
		Challenge: ChallengeConfig{
			Concurrency:                 1,
			SortBy:                      "best",
			Preference:                  "none",
			AcceptBot:                   true,
			MaxIncrement:                20,
			MinIncrement:                0,
			MaxBase:                     1800,
			MinBase:                     0,
			MaxDays:                     14,
			MinDays:                     1,
			Variants:                    []string{"standard"},
			TimeControls:                []string{"bullet", "blitz", "rapid", "classical", "correspondence"},
			Modes:                       []string{"casual", "rated"},
			RecentBotChallengeAge:       60,
			MaxRecentBotChallenges:      2,
			MaxSimultaneousGamesPerUser: 5,
		},
		Greeting: GreetingConfig{
			Hello:             Messages{"Hi! I'm {me}. Good luck! Type !help for a list of commands I can respond to."},
			Goodbye:           Messages{"Good game!"},
			HelloSpectators:   Messages{"Hi! I'm {me}. Type !help for a list of commands I can respond to."},
			GoodbyeSpectators: Messages{"Thanks for watching!"},
		},
		Tournaments: TournamentConfig{
			CheckPeriod: 300, JoinStarted: true, JoinWithin: 720, MatchChallengeSettings: true, WithdrawOnStop: true,
		},
		Matchmaking: MatchmakingConfig{
			ChallengeVariant:     "random",
			ChallengeTimeout:     30,
			ChallengeInitialTime: []int{60, 180},
			ChallengeIncrement:   []int{1, 2},
			OpponentMinRating:    600,
			OpponentMaxRating:    4000,
			RatingPreference:     "none",
			ChallengeMode:        "random",
			ChallengeFilter:      "none",
		},
	}
}

// Parse decodes YAML on top of the defaults, so omitted keys keep sane values.
func Parse(data []byte) (*Config, error) {
	c := Default()
	// Maps would otherwise be merged with defaults; let the user own them fully.
	c.Engine.UCIOptions = nil
	c.Engine.Polyglot.Book = nil
	if err := yaml.Unmarshal(data, c); err != nil {
		return nil, err
	}
	if c.Engine.UCIOptions == nil {
		c.Engine.UCIOptions = map[string]any{}
	}
	if c.Engine.Polyglot.Book == nil {
		c.Engine.Polyglot.Book = map[string][]string{}
	}
	return c, c.Validate()
}

func (c *Config) Marshal() ([]byte, error) { return yaml.Marshal(c) }

func (c *Config) Validate() error {
	var errs []string
	if c.URL == "" {
		c.URL = "https://lichess.org/"
	}
	if !strings.HasSuffix(c.URL, "/") {
		c.URL += "/"
	}
	switch c.Engine.Protocol {
	case "uci", "xboard", "homemade":
	default:
		errs = append(errs, fmt.Sprintf("engine.protocol must be uci, xboard or homemade (got %q)", c.Engine.Protocol))
	}
	if c.Engine.Name == "" {
		errs = append(errs, "engine.name is required")
	}
	if c.Challenge.Concurrency < 1 {
		errs = append(errs, "challenge.concurrency must be >= 1")
	}
	if c.Challenge.MinRating < 0 || c.Challenge.MaxRating < 0 || c.Challenge.RatingDifference < 0 {
		errs = append(errs, "challenge.min_rating, max_rating and rating_difference must be >= 0")
	}
	if c.Challenge.MinRating > 0 && c.Challenge.MaxRating > 0 && c.Challenge.MinRating > c.Challenge.MaxRating {
		errs = append(errs, "challenge.min_rating must not exceed challenge.max_rating")
	}
	if c.Tournaments.CheckPeriod < 60 {
		c.Tournaments.CheckPeriod = 60 // lichess asks API clients not to poll hard
	}
	if c.Tournaments.JoinWithin < 0 {
		c.Tournaments.JoinWithin = 0
	}
	c.Tournaments.Teams = normalizeTeams(c.Tournaments.Teams)
	c.Tournaments.JoinEmptyTeams = normalizeTeams(c.Tournaments.JoinEmptyTeams)
	// Empty enum values fall back to their defaults.
	def := func(p *string, d string) {
		if *p == "" {
			*p = d
		}
	}
	def(&c.Challenge.SortBy, "best")
	def(&c.Challenge.Preference, "none")
	def(&c.Matchmaking.RatingPreference, "none")
	def(&c.Matchmaking.ChallengeMode, "random")
	def(&c.Matchmaking.ChallengeFilter, "none")
	def(&c.Matchmaking.ChallengeVariant, "random")
	def(&c.PGNFileGrouping, "game")
	def(&c.Engine.Polyglot.Selection, "weighted_random")
	def(&c.Engine.OnlineMoves.ChessDB.MoveQuality, "good")
	def(&c.Engine.OnlineMoves.LichessCloudAnalysis.MoveQuality, "best")
	def(&c.Engine.OnlineMoves.LichessOpeningExplorer.Source, "masters")
	def(&c.Engine.OnlineMoves.LichessOpeningExplorer.Sort, "winrate")
	def(&c.Engine.OnlineMoves.OnlineEGTB.Source, "lichess")
	def(&c.Engine.OnlineMoves.OnlineEGTB.MoveQuality, "best")
	oneOf := func(field, v string, allowed ...string) {
		for _, a := range allowed {
			if v == a {
				return
			}
		}
		errs = append(errs, fmt.Sprintf("%s must be one of %s (got %q)", field, strings.Join(allowed, ", "), v))
	}
	oneOf("challenge.sort_by", c.Challenge.SortBy, "best", "first")
	oneOf("challenge.preference", c.Challenge.Preference, "none", "human", "bot")
	oneOf("matchmaking.rating_preference", c.Matchmaking.RatingPreference, "none", "high", "low")
	oneOf("matchmaking.challenge_mode", c.Matchmaking.ChallengeMode, "casual", "rated", "random")
	oneOf("matchmaking.challenge_filter", c.Matchmaking.ChallengeFilter, "none", "coarse", "fine")
	oneOf("pgn_file_grouping", c.PGNFileGrouping, "game", "opponent", "all")
	oneOf("engine.polyglot.selection", c.Engine.Polyglot.Selection, "weighted_random", "uniform_random", "best_move")
	if c.Matchmaking.AllowMatchmaking && len(c.Matchmaking.ChallengeInitialTime) == 0 && len(c.Matchmaking.ChallengeDays) == 0 {
		errs = append(errs, "matchmaking needs challenge_initial_time or challenge_days")
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// Clone returns a deep copy via YAML round-trip.
func (c *Config) Clone() *Config {
	b, _ := c.Marshal()
	n := Default()
	n.Engine.UCIOptions, n.Engine.Polyglot.Book = nil, nil
	_ = yaml.Unmarshal(b, n)
	return n
}

// TeamIDs tidies team ids or URLs as the tournaments.teams list is tidied.
func TeamIDs(in []string) []string { return normalizeTeams(in) }

// normalizeTeams turns team URLs ("https://lichess.org/team/my-team") into
// ids, drops blanks and duplicates, and lowercases them as lichess does.
func normalizeTeams(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if i := strings.Index(t, "/team/"); i >= 0 {
			t = t[i+len("/team/"):]
		}
		t = strings.ToLower(strings.Trim(strings.SplitN(t, "?", 2)[0], "/ "))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}
