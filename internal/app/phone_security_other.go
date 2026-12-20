//go:build !(windows && (amd64 || arm64))

package app

import "github.com/egoist/mygo"

func attachPhoneSecurityExternalSchemeBlocker(*mygo.Page, func(string)) func() {
	return nil
}
