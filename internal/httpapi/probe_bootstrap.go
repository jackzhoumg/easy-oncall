package httpapi

import (
	"context"
	"errors"
	"os"

	"github.com/jackc/pgx/v5"
	"github.com/jackzhoumg/easy-oncall/internal/auth"
	"github.com/jackzhoumg/easy-oncall/internal/store/sqlc"
)

const (
	probeSystemServiceName = "probe-system"
	probeIntegrationName   = "probe-system"
	controlPlaneProbeName  = "control-plane"
)

// BootstrapProbeDefaults 创建拨测所需的系统服务、内部接入点和默认 control-plane Probe。
func (s *Server) BootstrapProbeDefaults(ctx context.Context) error {
	policy, err := s.loadBuiltinAdminOnlyPolicy(ctx, s.queries)
	if err != nil {
		return err
	}
	if _, err := s.queries.GetServiceByName(ctx, probeSystemServiceName); errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.queries.CreateService(ctx, sqlc.CreateServiceParams{
			Name:                   probeSystemServiceName,
			EscalationPolicyID:     policy.ID,
			AggregateWindowSeconds: 300,
			IgnoreLabels:           []string{},
		}); err != nil && !isUniqueViolation(err) {
			return err
		}
	} else if err != nil {
		return err
	}

	if _, err := s.queries.GetIntegrationByName(ctx, probeIntegrationName); errors.Is(err, pgx.ErrNoRows) {
		_, hash, err := auth.NewToken()
		if err != nil {
			return err
		}
		if _, err := s.queries.CreateIntegration(ctx, sqlc.CreateIntegrationParams{
			Name:      probeIntegrationName,
			Type:      "probe",
			KeyHash:   hash,
			KeySuffix: hash[len(hash)-4:],
			Enabled:   true,
		}); err != nil && !isUniqueViolation(err) {
			return err
		}
	} else if err != nil {
		return err
	}

	token := os.Getenv("EASYONCALL_PROBE_REGISTER_TOKEN")
	if token == "" {
		return nil
	}
	if existing, err := s.queries.GetProbeByName(ctx, controlPlaneProbeName); err == nil {
		// 还没注册成功时，允许用当前环境变量里的令牌重新写入 hash，避免 compose 重建后卡在 pending。
		_, _ = s.db.Exec(ctx, `update probe_credentials set register_token_hash = $1 where probe_id = $2 and registered_at is null`, auth.HashToken(token), existing.ID)
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	probe, err := s.queries.CreateProbe(ctx, sqlc.CreateProbeParams{
		Name: controlPlaneProbeName, Location: "external", AllowPrivateTargets: true,
	})
	if err != nil {
		return err
	}
	return s.queries.CreateProbeCredential(ctx, sqlc.CreateProbeCredentialParams{
		ProbeID: probe.ID, RegisterTokenHash: auth.HashToken(token),
	})
}
