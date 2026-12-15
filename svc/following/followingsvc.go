// SPDX-FileCopyrightText: 2024 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2025 Danila Gorelko
// SPDX-FileCopyrightText: 2025 Timur Ismagilov <https://bouncepaw.com>
// SPDX-FileCopyrightText: 2026 Timur Ismagilov <https://bouncepaw.com>
//
// SPDX-License-Identifier: AGPL-3.0-only

package followingsvc

import (
	"context"
	"fmt"
	"log/slog"

	"git.sr.ht/~bouncepaw/betula/pkg/bxstr"
	apports "git.sr.ht/~bouncepaw/betula/ports/activitypub"
	followingports "git.sr.ht/~bouncepaw/betula/ports/following"
	notifports "git.sr.ht/~bouncepaw/betula/ports/notif"
	settingsports "git.sr.ht/~bouncepaw/betula/ports/settings"
	notiftypes "git.sr.ht/~bouncepaw/betula/types/notif"
)

type Service struct {
	actorRepo     apports.ActorRepository
	activityPub   apports.ActivityPub
	actorResolver apports.ActorResolver
	asm           apports.Assembly
	notifRepo     notifports.Repository
	settings      func() settingsports.Snapshot
}

var _ followingports.Service = &Service{}

func New(
	actorRepo apports.ActorRepository,
	activityPub apports.ActivityPub,
	actorResolver apports.ActorResolver,
	asm apports.Assembly,
	notifRepo notifports.Repository,
	settings func() settingsports.Snapshot,
) *Service {
	return &Service{
		actorRepo:     actorRepo,
		activityPub:   activityPub,
		actorResolver: actorResolver,
		asm:           asm,
		notifRepo:     notifRepo,
		settings:      settings,
	}
}

func (svc *Service) Follow(ctx context.Context, nickname string) (string, error) {
	actor, err := svc.actorResolver.ResolveActor(ctx, nickname, apports.ResolveActorOpts{TryHTMLAlternates: true})
	if err != nil {
		slog.Error("Failed to get actor to follow", "err", err, "nickname", nickname)
		return "", fmt.Errorf("failed to get actor %s: %w", nickname, err)
	}

	activity, err := svc.asm.NewFollowFromUs(actor.ID())
	if err != nil {
		slog.Error("Failed to create Follow activity", "err", err)
		return "", fmt.Errorf("failed to create Follow activity: %w", err)
	}

	err = svc.actorRepo.AddPendingFollowing(ctx, actor.ID())
	if err != nil {
		slog.Error("Failed to add pending following", "actorID", actor.ID(), "err", err)
		return "", fmt.Errorf("failed to add pending following %s: %w", actor.ID(), err)
	}

	err = actor.SendSerializedActivity(activity)
	if err != nil {
		slog.Error("Failed to send Follow activity", "err", err)
		if stopErr := svc.actorRepo.StopFollowing(ctx, actor.ID()); stopErr != nil {
			slog.Error("Failed to stop following", "actorID", actor.ID(), "err", stopErr)
		}
		return "", fmt.Errorf("failed to send activity to inbox: %w", err)
	}
	return actor.Acct(), nil
}

func (svc *Service) Unfollow(ctx context.Context, nickname string) error {
	actor, err := svc.actorResolver.ResolveActor(ctx, nickname, apports.ResolveActorOpts{})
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

	err = svc.actorRepo.StopFollowing(ctx, actor.ID())
	if err != nil {
		slog.Error("Failed to stop following", "actorID", actor.ID(), "err", err)
		return fmt.Errorf("failed to stop following: %w", err)
	}
	return nil
}

func (svc *Service) ReceiveFollow(ctx context.Context, event followingports.EventReceiveFollow) error {
	if !bxstr.IsValidURL(event.ActorID) {
		return fmt.Errorf("invalid actor ID %q", event.ActorID)
	}

	actor, err := svc.activityPub.ActorByID(ctx, event.ActorID, apports.GetActorsOpts{})
	if err != nil {
		return fmt.Errorf("failed to get actor %s: %w", event.ActorID, err)
	}

	if event.ObjectID != svc.settings().OurID() {
		slog.Info("Follow request for someone else", "actorID", event.ActorID, "objectID", event.ObjectID)
		activity, err := svc.asm.NewReject(event.OriginalActivity)
		if err != nil {
			return fmt.Errorf("failed to create Reject activity: %w", err)
		}
		if err := actor.SendSerializedActivity(activity); err != nil {
			return fmt.Errorf("failed to send Reject activity: %w", err)
		}
		return nil
	}

	slog.Info("Someone asked to follow us", "actorID", event.ActorID)
	activity, err := svc.asm.NewAccept(event.OriginalActivity)
	if err != nil {
		return fmt.Errorf("failed to create Accept activity: %w", err)
	}
	if err := actor.SendSerializedActivity(activity); err != nil {
		return fmt.Errorf("failed to send Accept activity: %w", err)
	}

	if err := svc.actorRepo.AddFollower(ctx, event.ActorID); err != nil {
		return fmt.Errorf("failed to add follower %s: %w", event.ActorID, err)
	}

	err = svc.notifRepo.Store(ctx, notiftypes.KindFollow, notiftypes.FollowPayload{
		ActorID: event.ActorID,
	})
	if err != nil {
		return fmt.Errorf("failed to store follow notification: %w", err)
	}
	return nil
}

func (svc *Service) ReceiveAccept(ctx context.Context, event followingports.EventReceiveAccept) error {
	// We assume that they are actually talking about us, because we filtered out wrong activities in the inbox.

	status, err := svc.actorRepo.SubscriptionStatus(ctx, event.ObjectID)
	if err != nil {
		return fmt.Errorf("failed to get subscription status of %s: %w", event.ObjectID, err)
	}
	if !status.IsPending() {
		slog.Warn("Received invalid Accept{Follow}, ignoring", "status", status, "activity", event.OriginalActivity)
		return nil
	}

	slog.Info("Received Accept{Follow}", "objectID", event.ObjectID)
	if err := svc.actorRepo.MarkAsSurelyFollowing(ctx, event.ObjectID); err != nil {
		return fmt.Errorf("failed to mark %s as surely following: %w", event.ObjectID, err)
	}
	return nil
}

func (svc *Service) ReceiveReject(ctx context.Context, event followingports.EventReceiveReject) error {
	// We assume that they are actually talking about us, because we filtered out wrong activities in the inbox.

	status, err := svc.actorRepo.SubscriptionStatus(ctx, event.ObjectID)
	if err != nil {
		return fmt.Errorf("failed to get subscription status of %s: %w", event.ObjectID, err)
	}
	if !status.IsPending() {
		slog.Warn("Received invalid Reject{Follow}, ignoring", "status", status, "activity", event.OriginalActivity)
		return nil
	}

	slog.Info("Received Reject{Follow}", "objectID", event.ObjectID)
	if err := svc.actorRepo.StopFollowing(ctx, event.ObjectID); err != nil {
		return fmt.Errorf("failed to stop following %s: %w", event.ObjectID, err)
	}
	return nil
}

func (svc *Service) ReceiveUndoFollow(
	ctx context.Context,
	event followingports.EventReceiveUndoFollow,
) error {
	if event.ObjectID != svc.settings().OurID() {
		slog.Info("Unfollow request for someone else, ignoring",
			"actorID", event.ActorID, "objectID", event.ObjectID)
		return apports.ErrMisaddressed
	}

	status, err := svc.actorRepo.SubscriptionStatus(ctx, event.ActorID)
	if err != nil {
		slog.Error("Failed to get subscription status", "actorID", event.ActorID, "err", err)
		return apports.ErrDB
	}
	if !status.TheyFollowUs() {
		slog.Info("Unfollow from non-follower, ignoring", "actorID", event.ActorID)
		return apports.ErrMisaddressed
	}

	slog.Info("Follower unfollowed us", "actorID", event.ActorID)
	if err := svc.actorRepo.RemoveFollower(ctx, event.ActorID); err != nil {
		slog.Error("Failed to remove follower", "actorID", event.ActorID, "err", err)
		return apports.ErrDB
	}

	return nil
}
