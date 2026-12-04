package admin

import (
	"chat/utils"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Fixed costs (19.92): what the site pays whatever it sells (the domain,
// the server...). The margin report spreads them over its days and shows
// the net profit: margin less fixed costs. They are kept in the config so
// every browser sees the same list.

type FixedCost struct {
	Name     string  `json:"name" mapstructure:"name" yaml:"name"`
	Amount   float64 `json:"amount" mapstructure:"amount" yaml:"amount"`
	Currency string  `json:"currency" mapstructure:"currency" yaml:"currency"` // CNY | USD
	Period   string  `json:"period" mapstructure:"period" yaml:"period"`       // month | year
}

// FixedCostRow is a fixed cost, what it is a month and its share of the
// report's days, in yuan.
type FixedCostRow struct {
	FixedCost
	Monthly float64 `json:"monthly"`
	Cost    float64 `json:"cost"`
}

const (
	fixedCostKey      = "margin_fixed_costs"
	fixedCostMaxItems = 20
	fixedCostMaxName  = 40
	fixedCostMax      = 1000000
	currencyCNY       = "CNY"
	currencyUSD       = "USD"
	periodMonth       = "month"
	periodYear        = "year"
)

// defaultFixedCosts: the site owner's own costs (domain at DNSPod, ¥90.25 a
// year; cloud server, $6 a month), used until the list is saved.
var defaultFixedCosts = []FixedCost{
	{Name: "域名", Amount: 90.25, Currency: currencyCNY, Period: periodYear},
	{Name: "云服务器", Amount: 6, Currency: currencyUSD, Period: periodMonth},
}

var saveFixedCosts = func(list []FixedCost) error {
	return utils.SaveConfig(fixedCostKey, list)
}

func loadFixedCosts() []FixedCost {
	if !viper.IsSet(fixedCostKey) {
		return append([]FixedCost{}, defaultFixedCosts...)
	}
	var list []FixedCost
	if err := viper.UnmarshalKey(fixedCostKey, &list); err != nil {
		return append([]FixedCost{}, defaultFixedCosts...)
	}
	if list == nil {
		list = []FixedCost{}
	}
	return list
}

func validateFixedCosts(list []FixedCost) ([]FixedCost, error) {
	if len(list) > fixedCostMaxItems {
		return nil, fmt.Errorf("最多 %d 项", fixedCostMaxItems)
	}
	result := make([]FixedCost, 0, len(list))
	for _, c := range list {
		c.Name = strings.TrimSpace(c.Name)
		if c.Name == "" {
			return nil, errors.New("请填写名称")
		}
		if len([]rune(c.Name)) > fixedCostMaxName {
			return nil, fmt.Errorf("名称最多 %d 个字", fixedCostMaxName)
		}
		if math.IsNaN(c.Amount) || c.Amount < 0 || c.Amount > fixedCostMax {
			return nil, fmt.Errorf("“%s”的金额要在 0 到 %d 之间", c.Name, fixedCostMax)
		}
		if c.Currency != currencyCNY && c.Currency != currencyUSD {
			return nil, fmt.Errorf("“%s”的币种只能是人民币或美元", c.Name)
		}
		if c.Period != periodMonth && c.Period != periodYear {
			return nil, fmt.Errorf("“%s”的周期只能是每月或每年", c.Name)
		}
		c.Amount = math.Round(c.Amount*100) / 100
		result = append(result, c)
	}
	return result, nil
}

// fixedMonthly is what a fixed cost is a month, in yuan: a year's ÷ 12;
// dollars at yuanPerUSD.
func fixedMonthly(c FixedCost, yuanPerUSD float64) float64 {
	monthly := c.Amount
	if c.Period == periodYear {
		monthly /= 12
	}
	if c.Currency == currencyUSD {
		monthly *= yuanPerUSD
	}
	return monthly
}

// fixedCostFor is a fixed cost's share of days, in yuan (the report takes
// months from periodOf, 19.95), counting 30 days
// as a month (19.93, the owner reads the 30-day report as a month: it
// takes exactly one month of the costs; 7 days 7/30 of a month, 90 days 3).
func fixedCostFor(c FixedCost, days int, yuanPerUSD float64) float64 {
	return fixedMonthly(c, yuanPerUSD) * float64(days) / 30
}

// FixedCostListAPI: GET /admin/report/fixed-costs
func FixedCostListAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "data": loadFixedCosts()})
}

type fixedCostForm struct {
	Costs []FixedCost `json:"costs"`
}

// FixedCostSaveAPI: POST /admin/report/fixed-costs {costs: [...]}
func FixedCostSaveAPI(c *gin.Context) {
	var form fixedCostForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "格式不对"})
		return
	}
	list, err := validateFixedCosts(form.Costs)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if err := saveFixedCosts(list); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list})
}
