package quota

import (
	"context"
	"fmt"
	"strings"
	"time"

	"cpa-usage-keeper/internal/cpa/dto/apicall"
)

const (
	codexWeeklyWindowSeconds          int64 = 7 * 24 * 60 * 60
	codexAnalyticsDailyWorkspaceUsage       = "https://chatgpt.com/backend-api/wham/analytics/daily-workspace-usage-counts"
)

type codexProvider struct {
	caller ManagementAPICaller
	config APICallConfig
}

func NewCodexProvider(caller ManagementAPICaller, config APICallConfig) ProviderHandler {
	return codexProvider{caller: caller, config: config}
}

func (p codexProvider) Check(ctx context.Context, input ProviderInput) (ProviderOutput, error) {
	// 官方接口已允许不带账号 ID；同步到账号时追加 header，否则只使用通用认证头刷新限额。
	headers := p.config.Headers
	if accountID := optionalAccountID(input.Identity.AccountID); accountID != "" {
		headers = mergeHeaders(headers, map[string]string{"Chatgpt-Account-Id": accountID})
	}
	// 统一调用 CPA api-call，由后端补齐固定 URL/header 和当前账号的动态 header。
	request := apicall.Request{
		AuthIndex: input.Identity.Identity,
		Method:    p.config.Method,
		URL:       p.config.URL,
		Header:    headers,
	}
	response, err := p.caller.CallManagementAPI(ctx, request)
	if err != nil {
		return ProviderOutput{}, err
	}
	usage, err := parseCodexUsagePayload(response)
	if err != nil {
		return ProviderOutput{}, err
	}
	usage.WeeklyCredits = p.fetchWeeklyCredits(ctx, input.Identity.Identity, headers, usage)
	return ProviderOutput{Provider: "codex", Result: CodexResult{Usage: usage}}, nil
}

func (p codexProvider) fetchWeeklyCredits(ctx context.Context, authIndex string, headers map[string]string, usage *CodexUsagePayload) *CodexWeeklyCredits {
	window := codexWeeklyUsageWindow(usage)
	if window == nil || window.ResetAt == 0 || window.LimitWindowSeconds <= 0 || window.UsedPercent <= 0 {
		return nil
	}
	cycleStartDate := codexDateOnly(time.Unix(window.ResetAt-window.LimitWindowSeconds, 0).UTC())
	endDate := codexDateOnly(time.Now().UTC().Add(24 * time.Hour))
	response, err := p.caller.CallManagementAPI(ctx, apicall.Request{
		AuthIndex: authIndex,
		Method:    "GET",
		URL:       codexDailyWorkspaceUsageURL(cycleStartDate, endDate),
		Header:    headers,
	})
	if err != nil {
		return nil
	}
	dailyUsage, err := parseCodexDailyUsagePayload(response)
	if err != nil {
		return nil
	}
	usedCredits := codexCurrentCycleCredits(dailyUsage, cycleStartDate)
	if usedCredits <= 0 {
		return nil
	}
	limitCredits := usedCredits / (window.UsedPercent / 100)
	remainingCredits := limitCredits - usedCredits
	if remainingCredits < 0 {
		remainingCredits = 0
	}
	return &CodexWeeklyCredits{
		Used:           usedCredits,
		Limit:          limitCredits,
		Remaining:      remainingCredits,
		CycleStartDate: cycleStartDate.Format("2006-01-02"),
		CycleEndDate:   endDate.Format("2006-01-02"),
		WindowSeconds:  window.LimitWindowSeconds,
	}
}

func codexWeeklyUsageWindow(usage *CodexUsagePayload) *CodexUsageWindow {
	if usage == nil || usage.RateLimit == nil {
		return nil
	}
	for _, window := range []*CodexUsageWindow{usage.RateLimit.SecondaryWindow, usage.RateLimit.PrimaryWindow} {
		if window != nil && window.LimitWindowSeconds == codexWeeklyWindowSeconds {
			return window
		}
	}
	return nil
}

func codexDailyWorkspaceUsageURL(startDate time.Time, endDate time.Time) string {
	return fmt.Sprintf(
		"%s?start_date=%s&end_date=%s&group_by=day",
		codexAnalyticsDailyWorkspaceUsage,
		startDate.Format("2006-01-02"),
		endDate.Format("2006-01-02"),
	)
}

func codexCurrentCycleCredits(payload *CodexDailyUsagePayload, cycleStartDate time.Time) float64 {
	if payload == nil {
		return 0
	}
	var credits float64
	for _, row := range payload.Data {
		rowDate, ok := parseCodexDate(row.Date)
		if !ok || rowDate.Before(cycleStartDate) || row.Totals == nil {
			continue
		}
		credits += row.Totals.Credits
	}
	return credits
}

func parseCodexDate(value string) (time.Time, bool) {
	parsed, err := time.Parse("2006-01-02", strings.TrimSpace(value))
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func codexDateOnly(value time.Time) time.Time {
	year, month, day := value.UTC().Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func optionalAccountID(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}
