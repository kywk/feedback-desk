package engineering

import (
	"airedale/internal/engineering/roles"
	"encoding/json"
)

type Input = roles.Input
type Result = roles.Result
type Factor = roles.Factor

func Encode(i Input) (json.RawMessage, error)               { return roles.Encode(i) }
func Validate(i Input, raw json.RawMessage) (Result, error) { return roles.Validate(i, raw) }
