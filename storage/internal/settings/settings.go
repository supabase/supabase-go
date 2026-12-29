// Package settings resolves the options of the bucket creation and update calls into the
// [Parameters] they set, which marshal as the settings part of either request's body. The option
// type of package bucketsettings embeds a [Setter], through which [Resolve] applies it.
package settings

// Parameters holds the bucket settings a call's options set, each nil until an option sets it. It
// marshals to a JSON object of the set fields alone, so a setting no option set is absent from a
// request rather than sent as a zero value. An AllowedMIMETypes that points at a nil slice marshals
// as null, which is how a request removes the restriction.
type Parameters struct {
	Public           *bool     `json:"public,omitzero"`
	FileSizeLimit    *int64    `json:"file_size_limit,omitzero"`
	AllowedMIMETypes *[]string `json:"allowed_mime_types,omitzero"`
}

// Setter sets one parameter.
type Setter func(*Parameters)

func (s Setter) apply(parameters *Parameters) { s(parameters) }

// applier is satisfied by every option type that embeds a Setter.
type applier interface {
	apply(parameters *Parameters)
}

// Resolve applies options, in the order they are supplied, to an empty Parameters and returns the
// result. A nil option sets nothing.
func Resolve[O any](options []O) Parameters {
	var parameters Parameters
	for _, option := range options {
		if applicable, ok := any(option).(applier); ok {
			applicable.apply(&parameters)
		}
	}
	return parameters
}
