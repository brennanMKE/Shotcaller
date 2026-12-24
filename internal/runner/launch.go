package runner

// Launch is what the app writes to a runner it starts, as one line of JSON on
// standard input. The key is then in no argument list or environment. When the
// input closes, the app is gone and the runner stops.
type Launch struct {
	URL    string   `json:"url"`
	Key    string   `json:"key"`
	Config string   `json:"config"`
	State  string   `json:"state"`
	Hide   []string `json:"hide"`
}
