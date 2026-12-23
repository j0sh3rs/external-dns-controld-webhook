/*
Copyright 2026 j0sh3rs.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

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
