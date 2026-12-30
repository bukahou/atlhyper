package mac

import "strings"

// modelText 名字、型号、芯片合成一句；少了哪样就不写哪样
func modelText(name, model, chip string) string {
	switch {
	case name == "":
		name = model
	case model != "":
		name += " (" + model + ")"
	}
	return strings.Trim(name+", "+chip, ", ")
}
