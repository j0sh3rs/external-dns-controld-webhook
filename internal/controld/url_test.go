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
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateBaseURL(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://api.controld.com":  true,
		"http://api.controld.com":   false,
		"http://127.0.0.1:8080":     true,
		"http://[::1]:8080":         true,
		"http://localhost:8080":     true,
		"http://localhost.evil.com": false,
		"ftp://api.controld.com":    false,
		"api.controld.com":          false,
		"":                          false,
	} {
		if ok {
			assert.NoError(t, ValidateBaseURL(url), url)
		} else {
			assert.Error(t, ValidateBaseURL(url), url)
		}
	}
}
