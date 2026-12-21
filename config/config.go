// Package config loads small, flat, typed application configurations from env.
// It does not read .env files, interpolate secrets, or use third-party modules.
package config

import (
	"encoding"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

var durationType = reflect.TypeFor[time.Duration]()

type validator interface{ Validate() error }

// Load supports exported fields tagged `env:"NAME"`, optionally with
// `default:"value"` and `required:"true"`. Supported kinds are string,
// bool, integer, unsigned integer, float, time.Duration, and fields that
// implement encoding.TextUnmarshaler (pointer receiver).
//
// An empty variable counts as unset, so its default applies. All invalid
// fields are reported together, and Validate runs only if there are none.
// Load's own errors name the variable but never include its value, which may
// be a secret. Errors returned by Validate are passed through unchanged.
func Load[T any]() (T, error) {
	var out T
	v := reflect.ValueOf(&out).Elem()
	if v.Kind() != reflect.Struct {
		return out, errors.New("config: T must be a struct")
	}
	typ := v.Type()
	var errs []error
	for i := 0; i < v.NumField(); i++ {
		field := typ.Field(i)
		name := field.Tag.Get("env")
		if name == "" || name == "-" {
			continue
		}
		if !v.Field(i).CanSet() {
			errs = append(errs, fmt.Errorf("config: field %s must be exported", field.Name))
			continue
		}
		value := os.Getenv(name)
		if field.Tag.Get("required") == "true" && strings.TrimSpace(value) == "" {
			errs = append(errs, fmt.Errorf("config: %s is required", name))
			continue
		}
		if value == "" {
			value = field.Tag.Get("default")
		}
		if value == "" {
			continue
		}
		if err := setValue(v.Field(i), value); err != nil {
			errs = append(errs, fmt.Errorf("config: %s: %w", name, err))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return out, err
	}
	if valid, ok := any(&out).(validator); ok {
		if err := valid.Validate(); err != nil {
			return out, fmt.Errorf("config: validate: %w", err)
		}
	}
	return out, nil
}

// invalid deliberately drops the parser's error: strconv, time and most
// UnmarshalText implementations quote the raw input.
func invalid(dst reflect.Value) error {
	return fmt.Errorf("invalid value for type %s", dst.Type())
}

func setValue(dst reflect.Value, raw string) error {
	if dst.CanAddr() {
		if unmarshaler, ok := dst.Addr().Interface().(encoding.TextUnmarshaler); ok {
			if unmarshaler.UnmarshalText([]byte(raw)) != nil {
				return invalid(dst) // the original error may quote the value
			}
			return nil
		}
	}
	if dst.Type() == durationType {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return invalid(dst)
		}
		dst.SetInt(int64(d))
		return nil
	}
	switch dst.Kind() {
	case reflect.String:
		dst.SetString(raw)
	case reflect.Bool:
		n, err := strconv.ParseBool(raw)
		if err != nil {
			return invalid(dst)
		}
		dst.SetBool(n)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, dst.Type().Bits())
		if err != nil {
			return invalid(dst)
		}
		dst.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(raw, 10, dst.Type().Bits())
		if err != nil {
			return invalid(dst)
		}
		dst.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(raw, dst.Type().Bits())
		if err != nil {
			return invalid(dst)
		}
		dst.SetFloat(n)
	default:
		return fmt.Errorf("unsupported type %s (use an exported scalar field)", dst.Type())
	}
	return nil
}
