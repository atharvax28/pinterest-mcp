package pinterest

import "net/http"

// NewTestClient is a client whose network is rt, with no waiting between retries.
func NewTestClient(rt http.RoundTripper) *Client { return newClient(rt, 0) }
