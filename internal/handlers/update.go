package handlers

import "errors"

func HandleUpdateRequest() error {
	return errors.New("self-update is disabled until AniLoom has a verified release channel")
}
