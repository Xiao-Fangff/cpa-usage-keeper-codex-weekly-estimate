package quota

import (
	"context"
	"strings"
	"time"

	"cpa-usage-keeper/internal/entities"
	"gorm.io/gorm"
)

func enrichQuotaRowsWithLocalEstimate(ctx context.Context, db *gorm.DB, authIndex string, output ProviderOutput, rows []QuotaRow) []QuotaRow {
	result, ok := codexResultFromProviderOutput(output)
	if !ok || result.Usage == nil || db == nil {
		return rows
	}
	window := codexWeeklyUsageWindow(result.Usage)
	if window == nil || window.ResetAt == 0 || window.LimitWindowSeconds <= 0 || window.UsedPercent <= 0 {
		return rows
	}
	weeklyIndex := codexWeeklyQuotaRowIndex(rows, window.LimitWindowSeconds)
	if weeklyIndex < 0 || rows[weeklyIndex].Limit != nil {
		return rows
	}
	cycleStart := time.Unix(window.ResetAt-window.LimitWindowSeconds, 0).UTC()
	usedUSD, ok := localUsageUSDForAuthIndex(ctx, db, authIndex, cycleStart)
	if !ok || usedUSD <= 0 {
		return rows
	}
	limitUSD := usedUSD / (window.UsedPercent / 100)
	remainingUSD := limitUSD - usedUSD
	if remainingUSD < 0 {
		remainingUSD = 0
	}
	rows[weeklyIndex].Metric = "usd"
	rows[weeklyIndex].EstimateSource = "local_pricing"
	rows[weeklyIndex].Used = floatPtr(usedUSD)
	rows[weeklyIndex].Limit = floatPtr(limitUSD)
	rows[weeklyIndex].Remaining = floatPtr(remainingUSD)
	return rows
}

func codexResultFromProviderOutput(output ProviderOutput) (CodexResult, bool) {
	switch result := output.Result.(type) {
	case CodexResult:
		return result, true
	case *CodexResult:
		if result == nil {
			return CodexResult{}, false
		}
		return *result, true
	default:
		return CodexResult{}, false
	}
}

func codexWeeklyQuotaRowIndex(rows []QuotaRow, windowSeconds int64) int {
	for index, row := range rows {
		if row.Scope == "window" && row.Window != nil && row.Window.Seconds != nil && *row.Window.Seconds == windowSeconds {
			return index
		}
	}
	return -1
}

func localUsageUSDForAuthIndex(ctx context.Context, db *gorm.DB, authIndex string, cycleStart time.Time) (float64, bool) {
	priceSettings, err := localPriceSettingsByModel(ctx, db)
	if err != nil || len(priceSettings) == 0 {
		return 0, false
	}
	var events []entities.UsageEvent
	if err := db.WithContext(ctx).
		Where("timestamp >= ? AND TRIM(auth_index) = ?", cycleStart, strings.TrimSpace(authIndex)).
		Find(&events).Error; err != nil {
		return 0, false
	}
	var total float64
	for _, event := range events {
		pricing, ok := priceSettings[strings.TrimSpace(event.Model)]
		if !ok {
			continue
		}
		total += localUsageEventCost(event, pricing)
	}
	return total, total > 0
}

func localPriceSettingsByModel(ctx context.Context, db *gorm.DB) (map[string]entities.ModelPriceSetting, error) {
	var settings []entities.ModelPriceSetting
	if err := db.WithContext(ctx).Find(&settings).Error; err != nil {
		return nil, err
	}
	result := make(map[string]entities.ModelPriceSetting, len(settings))
	for _, setting := range settings {
		model := strings.TrimSpace(setting.Model)
		if model == "" {
			continue
		}
		result[model] = setting
	}
	return result, nil
}

func localUsageEventCost(event entities.UsageEvent, pricing entities.ModelPriceSetting) float64 {
	inputTokens := maxInt64(event.InputTokens, 0)
	outputTokens := maxInt64(event.OutputTokens, 0)
	cachedTokens := maxInt64(event.CachedTokens, 0)
	promptTokens := inputTokens - cachedTokens
	if promptTokens < 0 {
		promptTokens = 0
	}
	return (float64(promptTokens)/1_000_000)*pricing.PromptPricePer1M +
		(float64(outputTokens)/1_000_000)*pricing.CompletionPricePer1M +
		(float64(cachedTokens)/1_000_000)*pricing.CachePricePer1M
}

func maxInt64(value int64, minimum int64) int64 {
	if value < minimum {
		return minimum
	}
	return value
}
