package restmodels

// AttributeStatistic describes, for a given attribute name, how many
// devices store that attribute's value under each of the three possible
// types.
type AttributeStatistic struct {
	Name     string `json:"name"`
	NBoolean int    `json:"nBoolean"`
	NText    int    `json:"nText"`
	NNumeric int    `json:"nNumeric"`
}
