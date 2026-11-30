package schema

// SimpleTypeCarriesID reports the value program's single ID-ness predicate
// (I-016) for a completed simple type.
func (rt *schemaBuild) SimpleTypeCarriesID(id SimpleTypeID) (carries, ok bool) {
	if _, found := simpleTypeByID(rt.SimpleTypes, id); !found {
		return false, false
	}
	requirements, ok := rt.valueBuilder.InputRequirements(id)
	return requirements.CarriesID, ok
}
