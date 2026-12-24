package connector

import (
	"errors"

	"github.com/zalando/go-keyring"
)

// ErrSecretNotFound is what a Secrets answers for an account it does not have.
var ErrSecretNotFound = errors.New("connector: no such secret")

// Secrets keeps the secrets. The app uses Keychain, tests a fake.
type Secrets interface {
	Set(account, secret string) error // in place of the one there
	Get(account string) (string, error)
	Delete(account string) error
}

// Keychain keeps secrets in the login keychain of macOS, under the name
// Service. It goes through the security program of macOS, which gets a secret
// on its standard input, so none shows in a list of processes. The price is
// that whoever can run that program as the user can read them too. Reading
// them ourselves would tie them to the app, once it has a lasting signature.
//
// A secret can be about 3000 bytes long. A longer one is an error.
type Keychain struct{ Service string }

func (k Keychain) Set(account, secret string) error {
	return keyring.Set(k.Service, account, secret)
}

func (k Keychain) Get(account string) (string, error) {
	secret, err := keyring.Get(k.Service, account)
	return secret, missing(err)
}

func (k Keychain) Delete(account string) error {
	return missing(keyring.Delete(k.Service, account))
}

func missing(err error) error {
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrSecretNotFound
	}
	return err
}
