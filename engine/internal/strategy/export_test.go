package strategy

// GridLevelsForTest exposes the private ladder builder to the external golden
// tests without keeping it on the production Strategy interface.
func GridLevelsForTest(implementation Strategy, input Input) ([]GridLevelPlan, error) {
	provider, ok := implementation.(interface {
		getGridLevels(Input) ([]GridLevelPlan, error)
	})
	if !ok {
		panic("strategy does not expose grid levels")
	}

	return provider.getGridLevels(input)
}
