// Package pricing turns order lines into a total in cents.
package pricing

type Line struct {
	SKU string
	Qty int
}

var catalog = map[string]int{
	"beans-1kg": 2490,
	"grinder":   8900,
	"filter":    450,
}

// Quote returns the total for all lines after discounts.
func Quote(lines []Line, coupon string) int {
	subtotal := 0
	for _, l := range lines {
		subtotal += linePrice(l)
	}
	discount := couponDiscount(coupon, subtotal)
	return subtotal - discount + shipping(subtotal-discount)
}

func linePrice(l Line) int {
	price := catalog[l.SKU] * l.Qty
	if l.Qty >= 10 {
		price = price * 90 / 100 // bulk discount
	}
	return price
}

func couponDiscount(coupon string, subtotal int) int {
	switch coupon {
	case "":
		return 0
	case "WELCOME10":
		return subtotal / 10
	default:
		return 0
	}
}

func shipping(total int) int {
	if total >= 10000 {
		return 0 // free above 100 euros
	}
	return 590
}
