package genui

import (
	"bytes"
	"compress/gzip"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

// All algorithms and CLDR data are executable-embedded; the official source
// checkout and Node/npm are used only when rebuilding these vendor assets.
//
//go:embed vendor/computed/runtime.js vendor/computed/locales.json vendor/computed/locale-data/*.gz
var computedAssets embed.FS

var computedEngine struct {
	sync.Mutex
	initialized bool
	err         error
	computedRuntime
	loaded        map[string]bool
	readyLocales  map[string]bool
	numberLocales string
	pluralLocales string
}

func computedInitLocked() error {
	e := &computedEngine
	if e.initialized {
		return e.err
	}
	e.initialized = true
	source, err := computedAssets.ReadFile("vendor/computed/runtime.js")
	if err == nil {
		err = computedRuntimeInitLocked(string(source))
	}
	if err != nil {
		e.err = fmt.Errorf("load official GenUI computation runtime: %w", err)
		return e.err
	}
	var locales struct{ Number, Plural []string }
	manifest, err := computedAssets.ReadFile("vendor/computed/locales.json")
	if err == nil {
		err = json.Unmarshal(manifest, &locales)
	}
	if err != nil {
		e.err = err
		return err
	}
	numbers, _ := json.Marshal(locales.Number)
	plurals, _ := json.Marshal(locales.Plural)
	e.numberLocales, e.pluralLocales = string(numbers), string(plurals)
	e.loaded, e.readyLocales = map[string]bool{}, map[string]bool{}
	for _, kind := range []string{"number", "plural"} {
		if err = computedLoadLocaleLocked(kind, "en"); err != nil {
			e.err = err
			return err
		}
	}
	e.readyLocales[""] = true
	e.readyLocales["en"] = true
	return nil
}

func computedLoadLocaleLocked(kind, name string) error {
	key := kind + "-" + name
	if computedEngine.loaded[key] {
		return nil
	}
	data, err := computedAssets.ReadFile("vendor/computed/locale-data/" + key + ".js.gz")
	if err != nil {
		return fmt.Errorf("load Intl locale %s: %w", key, err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	source, err := io.ReadAll(reader)
	closeErr := reader.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = computedRuntimeLoadLocaleLocked("intl-"+key+".js", string(source)); err != nil {
		return err
	}
	computedEngine.loaded[key] = true
	return nil
}

func computedPrepareLocalesLocked(spec Spec) error {
	for i, definition := range spec.Computed {
		if i >= 50 {
			break
		}
		if definition.Format == nil {
			continue
		}
		locale := definition.Format.Locale
		if computedEngine.readyLocales[locale] {
			continue
		}
		result, err := computedCallLocked("localeNames", locale, computedEngine.numberLocales, computedEngine.pluralLocales)
		if err != nil {
			// Official guard drops malformed locale tags and uses Intl's default.
			continue
		}
		var names []string
		if err = json.Unmarshal([]byte(result), &names); err != nil {
			return err
		}
		if len(names) != 2 {
			return fmt.Errorf("Intl locale resolver returned %d locale names", len(names))
		}
		if err = computedLoadLocaleLocked("number", names[0]); err != nil {
			return err
		}
		if err = computedLoadLocaleLocked("plural", names[1]); err != nil {
			return err
		}
		computedEngine.readyLocales[locale] = true
	}
	return nil
}

func computedJSONCall(method string, args ...any) (string, error) {
	computedEngine.Lock()
	defer computedEngine.Unlock()
	if err := computedInitLocked(); err != nil {
		return "", err
	}
	return computedCallLocked(method, args...)
}
