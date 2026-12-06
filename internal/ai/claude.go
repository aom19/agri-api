package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"agri-api/internal/domain"
	"agri-api/internal/logger"
	"agri-api/internal/usecase"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// tierModel leagă nivelul raportului ales în interfață de model și de efortul de raționament.
var tierModel = map[domain.AiAnalysisTier]struct {
	model  string
	effort anthropic.BetaOutputConfigEffort
}{
	domain.AiAnalysisTierStandard: {model: "claude-sonnet-5-5", effort: anthropic.BetaOutputConfigEffortMedium},
	domain.AiAnalysisTierPremium:  {model: "claude-opus-5-5", effort: anthropic.BetaOutputConfigEffortHigh},
}

const (
	// Răspunsul are câteva mii de tokeni; plafonul lasă loc și raționamentului (adaptiv).
	maxTokens      = 16000
	requestTimeout = 4 * time.Minute
)

// ClaudeAnalyzer trimite analiza către Claude (implementează usecase.AiAnalysisModel).
type ClaudeAnalyzer struct {
	client anthropic.Client
	log    *logger.Logger
}

// NewClaudeAnalyzer creează clientul. Fără cheie explicită, SDK-ul folosește ANTHROPIC_API_KEY sau
// profilul din `ant auth login`; lipsa oricărei chei apare abia la prima cerere (ErrAiUnavailable).
func NewClaudeAnalyzer(apiKey string, log *logger.Logger) *ClaudeAnalyzer {
	opts := []option.RequestOption{option.WithRequestTimeout(requestTimeout), option.WithMaxRetries(2)}
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	return &ClaudeAnalyzer{client: anthropic.NewClient(opts...), log: log}
}

func (a *ClaudeAnalyzer) Analyze(ctx context.Context, request domain.AiModelRequest) (*domain.AiModelResponse, error) {
	config, ok := tierModel[request.Tier]
	if !ok {
		return nil, fmt.Errorf("%w: nivel necunoscut %q", usecase.ErrAiInvalidRequest, request.Tier)
	}

	message, err := a.client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     config.model,
		MaxTokens: maxTokens,
		System: []anthropic.BetaTextBlockParam{{
			Text:         systemPrompt,
			CacheControl: anthropic.NewBetaCacheControlEphemeralParam(),
		}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(request.UserMessage)),
		},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Effort: config.effort,
			Format: anthropic.BetaJSONOutputFormatParam{Schema: reportAnalysisSchema},
		},
		// un refuz al filtrelor de siguranță e preluat, în aceeași cerere, de modelul de rezervă
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
	})
	if err != nil {
		return nil, translateError(err, a.log)
	}

	switch message.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return nil, fmt.Errorf("%w (%s)", usecase.ErrAiRefused, message.StopDetails.Category)
	case anthropic.BetaStopReasonMaxTokens:
		return nil, fmt.Errorf("%w: răspunsul a depășit limita de lungime", usecase.ErrAiIncomplete)
	}

	var text string
	for _, block := range message.Content {
		if block.Type == "text" {
			text += block.AsText().Text
		}
	}
	var result domain.AiAnalysisResult
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("%w: %v", usecase.ErrAiIncomplete, err)
	}

	return &domain.AiModelResponse{
		Model:            string(message.Model),
		Result:           result,
		InputTokens:      message.Usage.InputTokens,
		OutputTokens:     message.Usage.OutputTokens,
		CacheReadTokens:  message.Usage.CacheReadInputTokens,
		CacheWriteTokens: message.Usage.CacheCreationInputTokens,
	}, nil
}

// translateError traduce erorile API-ului în erorile aplicației, cu un mesaj pe care îl poate
// arăta interfața. Erorile de rețea și 5xx au fost deja reîncercate de SDK.
func translateError(err error, log *logger.Logger) error {
	var apiErr *anthropic.Error
	if errors.As(err, &apiErr) {
		switch {
		case apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden:
			return fmt.Errorf("%w: cheia API Anthropic lipsește sau nu e validă", usecase.ErrAiUnavailable)
		case apiErr.StatusCode == http.StatusTooManyRequests:
			return fmt.Errorf("%w: încearcă din nou peste un minut", usecase.ErrAiRateLimited)
		case apiErr.StatusCode >= 500:
			return fmt.Errorf("%w: serviciul Anthropic răspunde cu eroarea %d", usecase.ErrAiUnavailable, apiErr.StatusCode)
		}
		return fmt.Errorf("cererea către modelul AI a fost respinsă (%d): %w", apiErr.StatusCode, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: modelul nu a răspuns în %s", usecase.ErrAiUnavailable, requestTimeout)
	}
	// Altfel e o problemă de configurare (de ex. nicio cheie API) sau de rețea: mesajul SDK-ului e
	// lung și tehnic, deci rămâne în jurnal, iar interfața primește doar ce trebuie făcut (T65).
	if log != nil {
		log.Warnf("analiza AI: cererea către Anthropic a eșuat: %v", err)
	}
	return fmt.Errorf("%w: cheia API Anthropic nu e configurată sau serviciul nu poate fi contactat; detaliile sunt în jurnalul serverului", usecase.ErrAiUnavailable)
}
