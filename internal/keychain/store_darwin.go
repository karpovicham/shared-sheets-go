package keychain

import (
	"encoding/json"
	"errors"

	kc "github.com/keybase/go-keychain"

	"shared-sheets-go/internal/credentials"
)

const service = "Shared Sheets MCP Google OAuth Go"

type item struct{ service, account string }

func (i item) query() kc.Item {
	q := kc.NewItem()
	q.SetSecClass(kc.SecClassGenericPassword)
	q.SetService(i.service)
	q.SetAccount(i.account)
	return q
}

func (i item) read() (credentials.Data, bool, error) {
	q := i.query()
	q.SetReturnData(true)
	q.SetMatchLimit(kc.MatchLimitOne)
	matches, err := kc.QueryItem(q)
	if err != nil || len(matches) == 0 {
		return credentials.Data{}, false, err
	}
	data := matches[0].Data
	defer clear(data)
	var cfg credentials.Data
	if len(matches) != 1 || json.Unmarshal(data, &cfg) != nil {
		return credentials.Data{}, false, errors.New("invalid Keychain entry")
	}
	return cfg, true, nil
}

func (i item) save(cfg credentials.Data) error {
	data, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	defer clear(data)
	update := kc.NewItem()
	update.SetData(data)
	err = kc.UpdateItem(i.query(), update)
	if !errors.Is(err, kc.ErrorItemNotFound) {
		return err
	}
	entry := i.query()
	entry.SetData(data)
	return kc.AddItem(entry)
}
