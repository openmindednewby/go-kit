package money_test

import (
	"fmt"
	"math/big"

	"github.com/openmindednewby/go-kit/money"
)

func ExamplePercent() {
	rated, _ := money.Percent(big.NewRat(5, 1), []money.Cents{1010, 1010, 1010})

	fmt.Println(rated.Total, rated.Parts)
	// Output: 1.52 [0.51 0.51 0.50]
}

func ExamplePart() {
	three, one := big.NewRat(3, 1), big.NewRat(1, 1)
	for done := range int64(3) {
		part, _ := money.Part(1000, big.NewRat(done, 1), one, three)
		fmt.Println(part)
	}
	// Output:
	// 3.33
	// 3.34
	// 3.33
}
