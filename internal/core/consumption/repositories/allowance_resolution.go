package repositories

import (
	"context"
	"sort"
	"time"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	db "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
)

type allowancePlanHistory struct {
	plan      db.AllowancePlan
	revisions []db.AllowancePlanRevision
}
type allowanceTimeline struct {
	revisions []db.AllowanceRevision
	plans     map[uuid.UUID]allowancePlanHistory
}
type resolvedAllowanceRevision struct {
	revision    db.AllowanceRevision
	planVersion *int64
	planKey     *string
	planName    *string
}

func loadAllowanceTimeline(ctx context.Context, q *db.Queries, id uuid.UUID) (allowanceTimeline, error) {
	rows, err := q.AllowanceRevisionTimeline(ctx, id)
	if err != nil {
		return allowanceTimeline{}, err
	}
	t := allowanceTimeline{revisions: rows, plans: make(map[uuid.UUID]allowancePlanHistory)}
	minimumVersions := make(map[uuid.UUID]int64)
	for _, r := range rows {
		if r.PlanID.Valid && r.PlanVersion != nil {
			id := uuid.UUID(r.PlanID.Bytes)
			previous, exists := minimumVersions[id]
			if !exists || *r.PlanVersion < previous {
				minimumVersions[id] = *r.PlanVersion
			}
		}
	}

	for _, r := range rows {
		if !r.PlanID.Valid {
			continue
		}
		planID := uuid.UUID(r.PlanID.Bytes)
		if _, ok := t.plans[planID]; ok {
			continue
		}
		// Shared plan locks allow independent customer renewals to run concurrently,
		// while serializing publication/archive against the logical revision choice.
		p, e := q.LockAllowancePlanByID(ctx, planID)
		if e != nil {
			return t, e
		}
		versions, e := q.AllowancePlanRevisions(ctx, db.AllowancePlanRevisionsParams{PlanID: planID, MinimumVersion: minimumVersions[planID], AllowanceID: id})
		if e != nil {
			return t, e
		}
		t.plans[planID] = allowancePlanHistory{plan: p, revisions: versions}
	}
	return t, nil
}
func (t allowanceTimeline) resolve(at time.Time) (resolvedAllowanceRevision, error) {
	index := sort.Search(len(t.revisions), func(i int) bool { return t.revisions[i].EffectiveAt.Time.After(at) }) - 1
	if index < 0 {
		return resolvedAllowanceRevision{}, models.ErrAllowanceNotFound
	}
	row := &t.revisions[index]
	r := resolvedAllowanceRevision{revision: *row}
	if !row.PlanID.Valid {
		return r, nil
	}
	start, _, _, err := (models.AllowanceSchedule{Unit: row.IntervalUnit, Count: row.IntervalCount, Anchor: row.ScheduleAnchorAt.Time}).Period(at)
	if err != nil {
		return r, err
	}
	history := t.plans[uuid.UUID(row.PlanID.Bytes)]
	versionIndex := sort.Search(len(history.revisions), func(i int) bool { return history.revisions[i].CreatedAt.Time.After(start) }) - 1
	// First assignment may deliberately begin before the selected plan existed.
	// Its selected version is a floor; later publications use logical renewals.
	if row.PlanVersion != nil {
		baseline := sort.Search(len(history.revisions), func(i int) bool { return history.revisions[i].Version >= *row.PlanVersion })
		if baseline < len(history.revisions) && (versionIndex < 0 || history.revisions[versionIndex].Version < *row.PlanVersion) {
			versionIndex = baseline
		}
	}
	var version *db.AllowancePlanRevision
	if versionIndex >= 0 {
		version = &history.revisions[versionIndex]
	}
	if version == nil {
		return r, models.ErrAllowanceInvalid
	}
	if row.PlanVersion != nil && version.Version > *row.PlanVersion {
		boundary, e := allowancePlanRevisionBoundary(row, version.CreatedAt.Time)
		if e != nil {
			return r, e
		}
		if boundary.After(r.revision.EffectiveAt.Time) {
			r.revision.EffectiveAt = timestamp(&boundary)
		}
	}
	r.revision.Quantity = version.Quantity
	r.revision.RolloverCap = version.RolloverCap
	r.revision.Enabled = version.Enabled
	key, name, v := history.plan.PlanKey, version.Name, version.Version
	r.planKey = &key
	r.planName = &name
	r.planVersion = &v
	return r, nil
}
func (t allowanceTimeline) nextTransition(r resolvedAllowanceRevision, at time.Time) (time.Time, error) {
	var next time.Time
	revisionIndex := sort.Search(len(t.revisions), func(i int) bool { return t.revisions[i].EffectiveAt.Time.After(at) })
	if revisionIndex < len(t.revisions) {
		next = t.revisions[revisionIndex].EffectiveAt.Time
	}
	if !r.revision.PlanID.Valid {
		return next, nil
	}
	history := t.plans[uuid.UUID(r.revision.PlanID.Bytes)]
	index := sort.Search(len(history.revisions), func(i int) bool { return history.revisions[i].CreatedAt.Time.After(at) })
	if r.revision.PlanVersion != nil {
		baselineEnd := sort.Search(len(history.revisions), func(i int) bool { return history.revisions[i].Version > *r.revision.PlanVersion })
		index = max(index, baselineEnd)
	}
	if index < len(history.revisions) {
		boundary, err := allowancePlanRevisionBoundary(&r.revision, history.revisions[index].CreatedAt.Time)
		if err != nil {
			return next, err
		}
		if next.IsZero() || boundary.Before(next) {
			next = boundary
		}
	}
	return next, nil
}

type allowanceIssuance struct {
	resolved                 resolvedAllowanceRevision
	start, end               time.Time
	quantity, carry, skipped int64
}

func (t allowanceTimeline) issuance(due, at time.Time, remaining int64, hasLast bool) (allowanceIssuance, error) {
	if !hasLast {
		r, err := t.resolve(at)
		if err != nil {
			return allowanceIssuance{}, err
		}
		start, end, index, err := (models.AllowanceSchedule{Unit: r.revision.IntervalUnit, Count: r.revision.IntervalCount, Anchor: r.revision.ScheduleAnchorAt.Time}).Period(at)
		if err != nil {
			return allowanceIssuance{}, err
		}
		qty := int64(0)
		if r.revision.Enabled {
			qty = r.revision.Quantity
		}
		return allowanceIssuance{resolved: r, start: start, end: end, quantity: qty, skipped: index}, nil
	}
	skipped := int64(0)
	// Fold untouched periods in bulk. Work grows with published policy changes,
	// never with the number of minutes or months missed while a worker was down.
	for {
		r, err := t.resolve(due)
		if err != nil {
			return allowanceIssuance{}, err
		}
		schedule := models.AllowanceSchedule{Unit: r.revision.IntervalUnit, Count: r.revision.IntervalCount, Anchor: r.revision.ScheduleAnchorAt.Time}
		_, _, dueIndex, err := schedule.Period(due)
		if err != nil {
			return allowanceIssuance{}, err
		}
		start, end, index, err := schedule.Period(at)
		if err != nil {
			return allowanceIssuance{}, err
		}
		next, err := t.nextTransition(r, due)
		if err != nil {
			return allowanceIssuance{}, err
		}
		boundary := start
		if !next.IsZero() && !next.After(at) && (next.Before(boundary) || next.Equal(boundary)) {
			boundary = next
		}
		if boundary.Before(due) {
			return allowanceIssuance{}, models.ErrAllowanceInvalid
		}
		_, _, boundaryIndex, err := schedule.Period(boundary)
		if err != nil {
			return allowanceIssuance{}, err
		}
		count := boundaryIndex - dueIndex
		if count > 0 {
			if r.revision.Enabled {
				remaining = r.revision.Quantity + models.AdvanceCarry(remaining, r.revision.Quantity, r.revision.RolloverCap, count-1)
			} else {
				remaining = 0
			}
			skipped += count
		}
		if !next.IsZero() && !next.After(at) && !next.After(boundary) {
			due = next
			continue
		}
		if index < dueIndex {
			return allowanceIssuance{}, models.ErrAllowanceInvalid
		}
		carry, qty := int64(0), int64(0)
		if r.revision.Enabled {
			carry = min(remaining, r.revision.RolloverCap)
			qty = r.revision.Quantity + carry
		}
		return allowanceIssuance{resolved: r, start: start, end: end, quantity: qty, carry: carry, skipped: skipped}, nil
	}
}
func (t allowanceTimeline) viewRevision(at time.Time) (*models.AllowanceRevision, error) {
	r, err := t.resolve(at)
	if err != nil {
		return nil, err
	}
	out := allowanceRevision(r.revision)
	out.PlanKey = r.planKey
	out.PlanName = r.planName
	out.PlanVersion = r.planVersion
	return out, nil
}

func allowancePlanRevisionBoundary(r *db.AllowanceRevision, published time.Time) (time.Time, error) {
	if !published.After(r.ScheduleAnchorAt.Time) {
		return r.ScheduleAnchorAt.Time, nil
	}
	start, end, _, err := (models.AllowanceSchedule{Unit: r.IntervalUnit, Count: r.IntervalCount, Anchor: r.ScheduleAnchorAt.Time}).Period(published)
	if err != nil {
		return time.Time{}, err
	}
	if start.Equal(published) {
		return start, nil
	}
	return end, nil
}
