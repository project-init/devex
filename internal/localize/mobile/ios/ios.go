package ios

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/project-init/devex/internal/localize/catalog"
	"github.com/project-init/devex/internal/localize/config"
	"github.com/project-init/devex/internal/ui"
)

type bundle struct {
	Language string          `json:"language"`
	Messages orderedMessages `json:"messages"`
}

type localizedMessage struct {
	id          string
	translation string
}

type orderedMessages []localizedMessage

type generatedBundle struct {
	language string
	data     []byte
	count    int
}

// Generate converts every message in each locale's catalog into an iOS l10n bundle.
func Generate(localesDir string, cfg config.IOSConfiguration, u *ui.UI) error {
	if err := validateConfig(localesDir, cfg); err != nil {
		return err
	}

	directories, err := catalog.LocaleDirs(localesDir)
	if err != nil {
		return err
	}

	bundles := make([]generatedBundle, 0, len(directories))
	for _, directory := range directories {
		language := filepath.Base(directory)
		catalogPath := filepath.Join(directory, catalog.OutFile)
		cat, err := catalog.Load(catalogPath)
		if err != nil {
			return err
		}

		if err := validateCatalog(catalogPath, cat); err != nil {
			return err
		}

		messages := make(orderedMessages, 0)
		for _, msg := range cat.Messages {
			translation, ok := msg.Text()
			if !ok || translation == "" {
				continue
			}
			messages = append(messages, localizedMessage{id: string(msg.ID), translation: translation})
		}

		data, err := json.MarshalIndent(bundle{Language: cat.Language, Messages: messages}, "", "  ")
		if err != nil {
			return err
		}
		bundles = append(bundles, generatedBundle{
			language: language,
			data:     append(data, '\n'),
			count:    len(messages),
		})
	}

	return writeBundles(cfg.OutputDir, bundles, u)
}

func (messages orderedMessages) MarshalJSON() ([]byte, error) {
	var output bytes.Buffer
	output.WriteByte('{')
	for index, msg := range messages {
		if index > 0 {
			output.WriteByte(',')
		}

		id, err := marshalJSONString(msg.id)
		if err != nil {
			return nil, err
		}
		translation, err := marshalJSONString(msg.translation)
		if err != nil {
			return nil, err
		}
		output.Write(id)
		output.WriteByte(':')
		output.Write(translation)
	}
	output.WriteByte('}')
	return output.Bytes(), nil
}

func marshalJSONString(value string) ([]byte, error) {
	var output bytes.Buffer
	encoder := json.NewEncoder(&output)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(output.Bytes(), []byte{'\n'}), nil
}

func validateConfig(localesDir string, cfg config.IOSConfiguration) error {
	missing := make([]string, 0, 2)
	if localesDir == "" {
		missing = append(missing, "localize.localesDir")
	}
	if cfg.OutputDir == "" {
		missing = append(missing, "localize.mobile.ios.outputDir")
	}
	if len(missing) > 0 {
		return fmt.Errorf("missing configuration: %s", strings.Join(missing, ", "))
	}
	return nil
}

func validateCatalog(path string, cat *catalog.Catalog) error {
	for _, msg := range cat.Messages {
		if _, object := msg.Translation.(map[string]any); object {
			return fmt.Errorf("%s contains plural/select translations; the iOS converter does not support them", path)
		}
	}

	badTokens := make([]string, 0)
	for _, msg := range cat.Messages {
		translation, ok := msg.Text()
		if !ok || translation == "" {
			continue
		}

		// A keyed id such as ["copyResetCodeText", "Sent to {Email}"] carries its placeholders in
		// the source message, not the key.
		allowed := toSet(append(catalog.Placeholders(string(msg.ID)), catalog.Placeholders(msg.Message)...))
		unexpected := difference(toSet(catalog.Placeholders(translation)), allowed)
		if len(unexpected) > 0 {
			badTokens = append(badTokens, fmt.Sprintf("%s -> %v", string(msg.ID), unexpected))
		}
	}
	if len(badTokens) > 0 {
		return fmt.Errorf(
			"%s has translations using placeholders their source message lacks:\n  %s",
			path,
			strings.Join(badTokens, "\n  "),
		)
	}
	return nil
}

func writeBundles(outputDir string, bundles []generatedBundle, u *ui.UI) error {
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return err
	}

	existing, err := filepath.Glob(filepath.Join(outputDir, "l10n-*.json"))
	if err != nil {
		return err
	}
	for _, path := range existing {
		if err := os.Remove(path); err != nil {
			return err
		}
	}

	for _, generated := range bundles {
		path := filepath.Join(outputDir, "l10n-"+generated.language+".json")
		if err := os.WriteFile(path, generated.data, 0o644); err != nil {
			return err
		}
		u.Success("Wrote %s (%d messages)", path, generated.count)
	}
	return nil
}

func toSet(values []string) map[string]struct{} {
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		set[value] = struct{}{}
	}
	return set
}

func difference(left map[string]struct{}, right map[string]struct{}) []string {
	values := make([]string, 0)
	for value := range left {
		if _, ok := right[value]; !ok {
			values = append(values, value)
		}
	}
	sort.Strings(values)
	return values
}
