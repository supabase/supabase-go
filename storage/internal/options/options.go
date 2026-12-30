// Package options resolves the functional options of a call into the parameters they set. A
// parameters type is any struct, an option type is a struct embedding the [Setter] of that
// parameters type and [Resolve] applies a slice of such options to a zero value of it. The option
// packages under storage declare the option types and the parameters packages under
// storage/internal declare the parameters.
package options

// Setter sets one parameter of P.
type Setter[P any] func(*P)

func (s Setter[P]) apply(parameters *P) { s(parameters) }

// applier is satisfied by every option type that embeds a Setter of P.
type applier[P any] interface {
	apply(parameters *P)
}

// Resolve applies options, in the order they are supplied, to a zero P and returns the result. A
// nil option, and an option that embeds no Setter of P, sets nothing.
func Resolve[P, O any](options []O) P {
	var parameters P
	for _, option := range options {
		if applicable, ok := any(option).(applier[P]); ok {
			applicable.apply(&parameters)
		}
	}
	return parameters
}
