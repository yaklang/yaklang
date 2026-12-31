package service

import (
	"bytes"
	"encoding/json"
)

func decodeStrictParams(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func presentParamKeys(data []byte) (map[string]json.RawMessage, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, err
	}
	return keys, nil
}

func (p *InspectParams) UnmarshalJSON(data []byte) error {
	type alias InspectParams
	var decoded alias
	if err := decodeStrictParams(data, &decoded); err != nil {
		return err
	}
	*p = InspectParams(decoded)
	keys, err := presentParamKeys(data)
	if err != nil {
		return err
	}
	_, p.maxSymbolsSet = keys["max_symbols"]
	_, p.limitSet = keys["limit"]
	return nil
}

func (p *AnalyzeParams) UnmarshalJSON(data []byte) error {
	type alias AnalyzeParams
	var decoded alias
	if err := decodeStrictParams(data, &decoded); err != nil {
		return err
	}
	*p = AnalyzeParams(decoded)
	keys, err := presentParamKeys(data)
	if err != nil {
		return err
	}
	_, p.maxSymbolsSet = keys["max_symbols"]
	_, p.limitSet = keys["limit"]
	_, p.depthSet = keys["depth"]
	return nil
}

func (p *SearchParams) UnmarshalJSON(data []byte) error {
	type alias SearchParams
	var decoded alias
	if err := decodeStrictParams(data, &decoded); err != nil {
		return err
	}
	*p = SearchParams(decoded)
	keys, err := presentParamKeys(data)
	if err != nil {
		return err
	}
	_, p.limitSet = keys["limit"]
	return nil
}

func (p *ProjectParams) UnmarshalJSON(data []byte) error {
	type alias ProjectParams
	var decoded alias
	if err := decodeStrictParams(data, &decoded); err != nil {
		return err
	}
	*p = ProjectParams(decoded)
	keys, err := presentParamKeys(data)
	if err != nil {
		return err
	}
	_, p.limitSet = keys["limit"]
	return nil
}
