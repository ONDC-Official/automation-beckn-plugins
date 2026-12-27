package sessioncache

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ONDC-Official/automation-beckn-plugins/workbench-main/internal/ondc/cache"
	"github.com/beckn-one/beckn-onix/pkg/plugin/definition"
)

type Service struct {
	Cache definition.Cache
}

func (s *Service) CheckIfSessionExists(ctx context.Context, sessionID string) (bool, error) {
	if strings.TrimSpace(sessionID) == "" {
		return false, nil
	}
	if s.Cache == nil {
		return false, errors.New("cache is nil")
	}
	raw, err := s.Cache.Get(ctx, sessionID)
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(raw) != "", nil
}

func (s *Service) LoadSessionThatExists(ctx context.Context, sessionID string) (*cache.SessionCache, error) {
	if s.Cache == nil {
		return nil, errors.New("cache is nil")
	}
	raw, err := s.Cache.Get(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("session not found")
	}

	var sess cache.SessionCache
	if err := json.Unmarshal([]byte(raw), &sess); err != nil {
		return nil, err
	}
	if sess.TransactionIds == nil {
		sess.TransactionIds = []string{}
	}
	if sess.FlowMap == nil {
		sess.FlowMap = map[string]string{}
	}
	return &sess, nil
}

// FLOWGEN: bug fix found during flowgen, but it affected Beckn sessions too. The PR's version
// decoded the session into cache.SessionCache and wrote that back, silently dropping every field
// the struct lacks, including the FD session fields, on a flow's first request.
// UpdateSessionCache records a transaction on the session: it appends to transactionIds and sets
// flowMap[flowID]. Every other field is written back exactly as it was read: the session is
// owned by ui-backend, which keeps fields this service has no struct field for (activeStep,
// formSubmissions, userId, an FD session's fdDeclaration, fdFlowgen and fdFixturesKey, ...), so a
// round trip through cache.SessionCache would drop them.
func (s *Service) UpdateSessionCache(ctx context.Context, sessionID, flowID, transactionID string, cacheTTL time.Duration) error {
	exists, err := s.CheckIfSessionExists(ctx, sessionID)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}

	raw, err := s.Cache.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return err
	}
	if doc == nil {
		return errors.New("session is not a JSON object")
	}

	var ids []string
	if v, ok := doc["transactionIds"]; ok && string(v) != "null" {
		if err := json.Unmarshal(v, &ids); err != nil {
			return err
		}
	}
	ids = append(ids, transactionID)
	flowMap := map[string]any{}
	if v, ok := doc["flowMap"]; ok && string(v) != "null" {
		if err := json.Unmarshal(v, &flowMap); err != nil {
			return err
		}
	}
	flowMap[flowID] = transactionID

	if doc["transactionIds"], err = json.Marshal(ids); err != nil {
		return err
	}
	if doc["flowMap"], err = json.Marshal(flowMap); err != nil {
		return err
	}
	bytes, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return s.Cache.Set(ctx, sessionID, string(bytes), cacheTTL)
}
