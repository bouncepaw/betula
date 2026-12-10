// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2025 Danila Gorelko
// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package apsvc

import (
	"context"
	"fmt"
	"log/slog"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	notifports "git.sr.ht/~bouncepaw/betula/ports/notif"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	webfingerports "git.sr.ht/~bouncepaw/betula/ports/webfinger"
	wwwports "git.sr.ht/~bouncepaw/betula/ports/www"
	notiftypes "git.sr.ht/~bouncepaw/betula/types/notif"
)

type FollowService struct {
	repo        apports.ActorRepository
	www         wwwports.WorldWideWeb
	activityPub apports.ActivityPub
	webfinger   webfingerports.WebFinger
	asm         apports.Assembly
	notifRepo   notifports.Repository
	settings    func() settingsports.Snapshot
}

var _ apports.FollowService = &FollowService{}

func NewFollowService(
	repo apports.ActorRepository,
	www wwwports.WorldWideWeb,
	activityPub apports.ActivityPub,
	webfinger webfingerports.WebFinger,
	asm apports.Assembly,
	notifRepo notifports.Repository,
	settings func() settingsports.Snapshot,
) *FollowService {
	return &FollowService{
		repo:        repo,
		www:         www,
		activityPub: activityPub,
		webfinger:   webfinger,
		asm:         asm,
		notifRepo:   notifRepo,
		settings:    settings,
	}
}

func (svc *FollowService) Follow(ctx context.Context, nickname string) (string, error) {
	actor, err := svc.resolveActor3Methods(ctx, nickname)
	if err != nil {
		slog.Error("Failed to get actor to follow", "err", err, "nickname", nickname)
		return "", fmt.Errorf("failed to get actor %s: %w", nickname, err)
	}

	activity, err := svc.asm.NewFollowFromUs(actor.ID())
	if err != nil {
		slog.Error("Failed to create Follow activity", "err", err)
		return "", fmt.Errorf("failed to create Follow activity: %w", err)
	}

	err = svc.repo.AddPendingFollowing(ctx, actor.ID())
	if err != nil {
		slog.Error("Failed to add pending following", "actorID", actor.ID(), "err", err)
		return "", fmt.Errorf("failed to add pending following %s: %w", actor.ID(), err)
	}

	err = actor.SendSerializedActivity(activity)
	if err != nil {
		slog.Error("Failed to send Follow activity", "err", err)
		if stopErr := svc.repo.StopFollowing(ctx, actor.ID()); stopErr != nil {
			slog.Error("Failed to stop following", "actorID", actor.ID(), "err", stopErr)
		}
		return "", fmt.Errorf("failed to send activity to inbox: %w", err)
	}
	return actor.Acct(), nil
}

func (svc *FollowService) Unfollow(ctx context.Context, nickname string) error {
	actor, err := svc.resolveActor2Methods(ctx, nickname)
	if err != nil {
		slog.Error("Failed to get actor to unfollow", "err", err, "nickname", nickname)
		return fmt.Errorf("failed to get actor %s: %w", nickname, err)
	}

	activity, err := svc.asm.NewUndoFollowFromUs(actor.ID())
	if err != nil {
		slog.Error("Failed to create Undo{Follow} activity", "err", err)
		return fmt.Errorf("failed to create Undo{Follow} activity: %w", err)
	}

	err = actor.SendSerializedActivity(activity)
	if err != nil {
		slog.Error("Failed to send Undo{Follow} activity; ignoring", "err", err)
		// Proceed with unfollowing even if sending failed
	}

	err = svc.repo.StopFollowing(ctx, actor.ID())
	if err != nil {
		slog.Error("Failed to stop following", "actorID", actor.ID(), "err", err)
		return fmt.Errorf("failed to stop following: %w", err)
	}
	return nil
}

func (svc *FollowService) ourID() string {
	settings := svc.settings()
	return settings.SiteURL + "/@" + settings.AdminUsername
}

func (svc *FollowService) ReceiveFollow(ctx context.Context, report apports.FollowReport) error {
	if !bxstr.IsValidURL(report.ActorID) {
		return fmt.Errorf("invalid actor ID %q", report.ActorID)
	}

	actor, err := svc.activityPub.ActorByID(ctx, report.ActorID, apports.GetActorsOpts{})
	if err != nil {
		return fmt.Errorf("failed to get actor %s: %w", report.ActorID, err)
	}

	if report.ObjectID != svc.ourID() {
		slog.Info("Follow request for someone else", "actorID", report.ActorID, "objectID", report.ObjectID)
		activity, err := svc.asm.NewReject(report.OriginalActivity)
		if err != nil {
			return fmt.Errorf("failed to create Reject activity: %w", err)
		}
		if err := actor.SendSerializedActivity(activity); err != nil {
			return fmt.Errorf("failed to send Reject activity: %w", err)
		}
		return nil
	}

	slog.Info("Someone asked to follow us", "actorID", report.ActorID)
	activity, err := svc.asm.NewAccept(report.OriginalActivity)
	if err != nil {
		return fmt.Errorf("failed to create Accept activity: %w", err)
	}
	if err := actor.SendSerializedActivity(activity); err != nil {
		return fmt.Errorf("failed to send Accept activity: %w", err)
	}

	if err := svc.repo.AddFollower(ctx, report.ActorID); err != nil {
		return fmt.Errorf("failed to add follower %s: %w", report.ActorID, err)
	}

	err = svc.notifRepo.Store(ctx, notiftypes.KindFollow, notiftypes.FollowPayload{
		ActorID: report.ActorID,
	})
	if err != nil {
		return fmt.Errorf("failed to store follow notification: %w", err)
	}
	return nil
}

func (svc *FollowService) ReceiveAccept(ctx context.Context, report apports.FollowReport) error {
	// We assume that they are actually talking about us, because we filtered out wrong activities in the inbox.

	status, err := svc.repo.SubscriptionStatus(ctx, report.ObjectID)
	if err != nil {
		return fmt.Errorf("failed to get subscription status of %s: %w", report.ObjectID, err)
	}
	if !status.IsPending() {
		slog.Warn("Received invalid Accept{Follow}, ignoring", "status", status, "activity", report.OriginalActivity)
		return nil
	}

	slog.Info("Received Accept{Follow}", "objectID", report.ObjectID)
	if err := svc.repo.MarkAsSurelyFollowing(ctx, report.ObjectID); err != nil {
		return fmt.Errorf("failed to mark %s as surely following: %w", report.ObjectID, err)
	}
	return nil
}

func (svc *FollowService) ReceiveReject(ctx context.Context, report apports.FollowReport) error {
	// We assume that they are actually talking about us, because we filtered out wrong activities in the inbox.

	status, err := svc.repo.SubscriptionStatus(ctx, report.ObjectID)
	if err != nil {
		return fmt.Errorf("failed to get subscription status of %s: %w", report.ObjectID, err)
	}
	if !status.IsPending() {
		slog.Warn("Received invalid Reject{Follow}, ignoring", "status", status, "activity", report.OriginalActivity)
		return nil
	}

	slog.Info("Received Reject{Follow}", "objectID", report.ObjectID)
	if err := svc.repo.StopFollowing(ctx, report.ObjectID); err != nil {
		return fmt.Errorf("failed to stop following %s: %w", report.ObjectID, err)
	}
	return nil
}
