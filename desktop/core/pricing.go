// Keework Framework 1.1.0 | LicenseRef-Keework-Open-Source-License | KW-FW-9d574a9875205aaa5649ec88

package main

import (
	"encoding/json"
	"errors"
	"math"
)

// Calculate on amounts as stated. Tax and unprovided expenses are intentionally
// excluded. Never infer an invoice type or substitute an industry tax rate.
type PriceCase struct {
	Cost   float64   `json:"cost"`
	Prices []float64 `json:"prices"`
}
type PriceRow struct {
	Price   float64 `json:"price"`
	Spread  float64 `json:"spread"`
	Percent float64 `json:"percent"`
}

func pricing(text string) (any, error) {
	var q PriceCase
	if len(text) > 1024 || json.Unmarshal([]byte(text), &q) != nil || len(q.Prices) == 0 || len(q.Prices) > 8 {
		return nil, errors.New("需要一项成本和 1 到 8 个价格")
	}
	cents := func(v float64) int64 {
		if v <= 0 || v > 1e10 || math.Abs(v*100-math.Round(v*100)) > 0.001 {
			return 0
		}
		return int64(math.Round(v * 100))
	}
	c := cents(q.Cost)
	if c == 0 {
		return nil, errors.New("请检查成本金额")
	}
	rows := []PriceRow{}
	for _, v := range q.Prices {
		price := cents(v)
		if price == 0 {
			return nil, errors.New("请检查价格")
		}
		rows = append(rows, PriceRow{float64(price) / 100, float64(price-c) / 100, math.Round(10000*float64(price-c)/float64(price)) / 100})
	}
	return object{"cost": float64(c) / 100, "rows": rows}, nil
}
