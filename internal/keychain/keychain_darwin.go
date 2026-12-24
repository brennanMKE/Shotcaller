package keychain

import (
	"errors"

	"github.com/keybase/go-keychain"
)

type system struct{}

// System is the login keychain. The Security framework lets only the program
// that saved a secret read it without asking. Do not use the security command
// instead, as other libraries do: agents may run it, and would be trusted too.
func System() Keychain { return system{} }

func (system) Available() bool { return true }

func item(name string) keychain.Item {
	i := keychain.NewItem()
	i.SetSecClass(keychain.SecClassGenericPassword)
	i.SetService(service)
	i.SetAccount(name)
	return i
}

func (system) Get(name string) (string, error) {
	query := item(name)
	query.SetMatchLimit(keychain.MatchLimitOne)
	query.SetReturnData(true)
	found, err := keychain.QueryItem(query)
	if err != nil {
		return "", err
	}
	if len(found) == 0 {
		return "", ErrMissing
	}
	return string(found[0].Data), nil
}

func (system) Set(name, secret string) error {
	add := item(name)
	add.SetLabel(service)
	add.SetData([]byte(secret))
	err := keychain.AddItem(add)
	if errors.Is(err, keychain.ErrorDuplicateItem) {
		data := keychain.NewItem()
		data.SetData([]byte(secret))
		err = keychain.UpdateItem(item(name), data)
	}
	return err
}

func (system) Delete(name string) error {
	err := keychain.DeleteItem(item(name))
	if errors.Is(err, keychain.ErrorItemNotFound) {
		return nil
	}
	return err
}
