package bad

import (
	_ "github.com/jinzhu/copier"          // want `nomapreflect: github.com/jinzhu/copier maps by reflection; write the mapping by hand`
	_ "github.com/mitchellh/mapstructure" // want `nomapreflect: github.com/mitchellh/mapstructure maps by reflection; write the mapping by hand`
)
