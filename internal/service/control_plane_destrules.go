package service

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/Resinat/Resin/internal/model"
	"github.com/Resinat/Resin/internal/proxy"
)

// DestRuleView is a destination rule plus its in-memory hit counter.
type DestRuleView struct {
	model.DestRule
	Hits int64 `json:"acertos"`
}

type DestRulesResponse struct {
	DefaultAction string         `json:"acao_padrao"`
	Rules         []DestRuleView `json:"regras"`
}

type PutDestRulesRequest struct {
	DefaultAction string           `json:"acao_padrao"`
	Rules         []model.DestRule `json:"regras"`
}

func (s *ControlPlaneService) destRulesResponse(rules []model.DestRule, defaultAction string) *DestRulesResponse {
	if !proxy.ValidDestAction(defaultAction) {
		defaultAction = proxy.DestActionPool
	}
	views := make([]DestRuleView, 0, len(rules))
	for _, rule := range rules {
		if rule.Ports == nil {
			rule.Ports = []int{}
		}
		views = append(views, DestRuleView{DestRule: rule, Hits: s.DestPolicy.Hits(rule.ID)})
	}
	return &DestRulesResponse{DefaultAction: defaultAction, Rules: views}
}

// GetDestRules returns the ordered destination rules.
func (s *ControlPlaneService) GetDestRules() (*DestRulesResponse, error) {
	if s == nil || s.Engine == nil {
		return nil, internal("destination rules service is not initialized", nil)
	}
	rules, defaultAction, err := s.Engine.ListDestRules()
	if err != nil {
		return nil, internal("list destination rules", err)
	}
	return s.destRulesResponse(rules, defaultAction), nil
}

// PutDestRules validates then replaces the whole rule list and applies it.
func (s *ControlPlaneService) PutDestRules(req PutDestRulesRequest) (*DestRulesResponse, error) {
	if s == nil || s.Engine == nil {
		return nil, internal("destination rules service is not initialized", nil)
	}
	if req.DefaultAction == "" {
		req.DefaultAction = proxy.DestActionPool
	}
	if !proxy.ValidDestAction(req.DefaultAction) {
		return nil, invalidArg("acao_padrao: must be pool, direto or bloquear")
	}
	seen := make(map[string]bool, len(req.Rules))
	rules := make([]model.DestRule, len(req.Rules))
	for i, rule := range req.Rules {
		if rule.ID == "" {
			rule.ID = uuid.New().String()
		}
		if seen[rule.ID] {
			return nil, invalidArg(fmt.Sprintf("regras[%d].id: duplicated", i))
		}
		seen[rule.ID] = true
		if msg := proxy.ValidateDestRule(rule); msg != "" {
			return nil, invalidArg(fmt.Sprintf("regras[%d].%s", i, msg))
		}
		rule.Order = i
		rules[i] = rule
	}

	s.destMu.Lock()
	defer s.destMu.Unlock()
	if err := s.Engine.ReplaceDestRules(rules, req.DefaultAction); err != nil {
		return nil, internal("persist destination rules", err)
	}
	s.DestPolicy.Set(rules, req.DefaultAction)
	return s.destRulesResponse(rules, req.DefaultAction), nil
}

// RecentDestBlocks returns the last block decisions, newest first.
func (s *ControlPlaneService) RecentDestBlocks() []proxy.BlockedDecision {
	return s.DestPolicy.RecentBlocks()
}
