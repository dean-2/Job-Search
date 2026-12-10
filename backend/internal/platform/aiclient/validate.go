package aiclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"time"
	"unicode/utf8"
)

func decodeResponse(body []byte) (ParseResponse, error) {
	var result ParseResponse
	if err := validate(body, reflect.TypeOf(result), 0, 0); err != nil {
		return result, err
	}
	err := json.Unmarshal(body, &result)
	return result, err
}

func validate(raw json.RawMessage, typ reflect.Type, max, itemMax int) error {
	if typ.Kind() == reflect.Pointer {
		if bytes.Equal(raw, []byte("null")) {
			return nil
		}
		return validate(raw, typ.Elem(), max, itemMax)
	}
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return errors.New("missing a required value")
	}
	switch typ.Kind() {
	case reflect.Struct:
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil || len(object) != typ.NumField() {
			return errors.New("unexpected object fields")
		}
		for i := range typ.NumField() {
			field := typ.Field(i)
			name := field.Tag.Get("json")
			limit, _ := strconv.Atoi(field.Tag.Get("max"))
			elementLimit, _ := strconv.Atoi(field.Tag.Get("itemmax"))
			if err := validate(object[name], field.Type, limit, elementLimit); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	case reflect.Slice:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil || len(items) > max {
			return errors.New("invalid collection")
		}
		for _, item := range items {
			if err := validate(item, typ.Elem(), itemMax, 0); err != nil {
				return err
			}
		}
	case reflect.String:
		var value string
		if err := json.Unmarshal(raw, &value); err != nil || (max > 0 && utf8.RuneCountInString(value) > max) {
			return errors.New("invalid text")
		}
		if typ == reflect.TypeFor[Date]() {
			if _, err := time.Parse(time.DateOnly, value); err != nil || len(value) != len(time.DateOnly) {
				return errors.New("invalid calendar date")
			}
		}
	case reflect.Bool:
		var value bool
		return json.Unmarshal(raw, &value)
	default:
		return errors.New("unsupported contract field")
	}
	return nil
}
