package sfvm

// GraphValueScope restricts graph navigation for one query. The scope belongs
// to the frame configuration, never to the shared program or its values.
// Implementations must be immutable while a query is running.
type GraphValueScope interface {
	FilterGraphValues(Values) Values
}

func WithGraphValueScope(scope GraphValueScope) Option {
	return func(config *Config) { config.graphScope = scope }
}

func (s *SFFrame) scopedGraphValues(values Values, err error) (Values, error) {
	if err != nil || s == nil || s.config == nil {
		return values, err
	}
	if s.config.graphScope != nil {
		return s.config.graphScope.FilterGraphValues(values), nil
	}
	return values, nil
}
