package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/huh/v2"

	"github.com/project-init/devex/internal/exitcode"
)

// ErrAborted is returned when the user leaves a prompt with Ctrl-C or Esc.
var ErrAborted = errors.New("cancelled at the prompt")

// MissingFlagError is returned when a command needs an answer but cannot prompt for it.
type MissingFlagError struct {
	Flag string
}

func (e *MissingFlagError) Error() string {
	return fmt.Sprintf("pass --%s: devex prompts only when stdin and stderr are terminals", e.Flag)
}

// Option is one choice in a Select prompt. Select points out a Suggested option with a marker.
type Option struct {
	Label     string
	Value     string
	Suggested bool
}

// suggestedMarker follows a suggested option's label, in color where stderr takes it. A
// no-break space keeps the pointer and the word on one line when the row wraps. Line-based
// prompts, which screen readers read aloud, print accessibleMarker instead.
const (
	suggestedMarker  = "◀\u00a0suggested"
	accessibleMarker = "(suggested)"
)

// Select asks the user to pick one option and returns its value. The option whose value is
// preselect starts highlighted. Without a terminal it fails with a MissingFlagError naming
// flag.
func (u *UI) Select(ctx context.Context, title string, options []Option, preselect, flag string) (string, error) {
	if !u.interactive {
		return "", &MissingFlagError{Flag: flag}
	}
	choices := make([]huh.Option[string], len(options))
	for index, option := range options {
		choices[index] = huh.NewOption(u.optionLabel(option), option.Value)
	}
	value := preselect
	if err := u.runForm(ctx, huh.NewSelect[string]().Title(title).Options(choices...).Value(&value)); err != nil {
		return "", err
	}
	return value, nil
}

// errNothingPicked is MultiSelect's validation message for an empty selection.
var errNothingPicked = errors.New("pick at least one, or press Esc to cancel")

// MultiSelect asks the user to pick one or more options and returns their values in the
// options' order. Nothing starts picked. Without a terminal it fails with a MissingFlagError
// naming flag.
func (u *UI) MultiSelect(ctx context.Context, title string, options []Option, flag string) ([]string, error) {
	if !u.interactive {
		return nil, &MissingFlagError{Flag: flag}
	}
	choices := make([]huh.Option[string], len(options))
	for index, option := range options {
		choices[index] = huh.NewOption(u.optionLabel(option), option.Value)
	}
	var values []string
	field := huh.NewMultiSelect[string]().Title(title).Options(choices...).Value(&values).
		Validate(func(picked []string) error {
			if len(picked) == 0 {
				return errNothingPicked
			}
			return nil
		})
	if err := u.runForm(ctx, field); err != nil {
		return nil, err
	}
	return values, nil
}

func (u *UI) optionLabel(option Option) string {
	switch {
	case !option.Suggested:
		return option.Label
	case u.accessible:
		return option.Label + " " + accessibleMarker
	}
	return option.Label + "  " + u.errStyle(suggestStyle, suggestedMarker)
}

// Choose returns flagValue when it is set and names one of options, and otherwise prompts like
// Select. A flagValue outside options fails with the valid values listed.
func (u *UI) Choose(ctx context.Context, title string, options []Option, preselect, flag, flagValue string) (string, error) {
	if flagValue == "" {
		return u.Select(ctx, title, options, preselect, flag)
	}
	values := make([]string, len(options))
	for index, option := range options {
		if option.Value == flagValue {
			return flagValue, nil
		}
		values[index] = option.Value
	}
	return "", exitcode.Newf(exitcode.Usage, "--%s must be one of %s, got %q", flag, strings.Join(values, ", "), flagValue)
}

// Confirm asks a yes-or-no question. --yes answers it. Without a terminal and without --yes it
// fails with a MissingFlagError naming --yes.
func (u *UI) Confirm(ctx context.Context, title string) (bool, error) {
	if u.opts.Yes {
		return true, nil
	}
	if !u.interactive {
		return false, &MissingFlagError{Flag: YesFlag}
	}
	var confirmed bool
	if err := u.runForm(ctx, huh.NewConfirm().Title(title).Value(&confirmed)); err != nil {
		return false, err
	}
	return confirmed, nil
}

func (u *UI) runForm(ctx context.Context, field huh.Field) error {
	form := huh.NewForm(huh.NewGroup(field)).
		WithInput(u.in).
		WithOutput(u.err).
		WithShowHelp(false).
		WithAccessible(u.accessible)
	if !u.errStyled {
		form = form.WithTheme(huh.ThemeFunc(huh.ThemeBase))
	}
	if err := form.RunWithContext(ctx); err != nil {
		if errors.Is(err, huh.ErrUserAborted) {
			return ErrAborted
		}
		return err
	}
	return nil
}
