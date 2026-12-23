package controld

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
)

func TestRequestFailuresAreErrors(t *testing.T) {
	broken := errors.New("broken")
	transport := func(resp *http.Response, err error) *http.Client {
		return &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return resp, err })}
	}
	for name, c := range map[string]*Client{
		"unbuildable request": NewClient("http://bad host", "token", nil),
		"transport":           NewClient("http://127.0.0.1", "token", transport(nil, broken)),
		"body read": NewClient("http://127.0.0.1", "token",
			transport(&http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(iotest.ErrReader(broken))}, nil)),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.ListProfiles(context.Background())
			assert.Error(t, err)
		})
	}
}
