package mariadb

import (
	"context"
	"slices"
	"testing"

	"github.com/Kaese72/device-store/ingestmodels"
	"github.com/Kaese72/huemie-lib/query"
)

func seedDevice(t *testing.T, persistence mariadbPersistence, adapterId int, bridgeIdentifier string) int {
	t.Helper()
	id, _, err := persistence.PostDevice(context.Background(), ingestmodels.IngestDevice{
		BridgeIdentifier: bridgeIdentifier,
		AdapterId:        adapterId,
	})
	if err != nil {
		t.Fatalf("failed to seed device %q: %v", bridgeIdentifier, err)
	}
	return id
}

func groupMembers(t *testing.T, persistence mariadbPersistence, adapterId int, bridgeIdentifier string) []int {
	t.Helper()
	groups, _, err := persistence.GetGroups(context.Background(), nil, nil, query.Pagination{})
	if err != nil {
		t.Fatalf("failed to get groups: %v", err)
	}
	for _, group := range groups {
		if group.AdapterId == adapterId && group.BridgeIdentifier == bridgeIdentifier {
			members := slices.Clone(group.DeviceIds)
			slices.Sort(members)
			return members
		}
	}
	t.Fatalf("group %q of adapter %d not found", bridgeIdentifier, adapterId)
	return nil
}

func TestPostGroupMapsDeviceBridgeIdentifiers(t *testing.T) {
	persistence := setupTestDB(t)
	ctx := context.Background()

	lightA := seedDevice(t, persistence, 1, "light-a")
	lightB := seedDevice(t, persistence, 1, "light-b")
	// Same bridge identifier on another adapter must never be matched.
	seedDevice(t, persistence, 2, "light-c")

	unmapped, err := persistence.PostGroup(ctx, ingestmodels.IngestGroup{
		Name:                    "Living room",
		BridgeIdentifier:        "room-1",
		AdapterId:               1,
		DeviceBridgeIdentifiers: []string{"light-a", "light-b", "light-c", "light-a"},
	})
	if err != nil {
		t.Fatalf("PostGroup returned an error: %v", err)
	}
	if !slices.Equal(unmapped, []string{"light-c"}) {
		t.Errorf("unmapped = %v, expected [light-c]", unmapped)
	}
	expected := []int{lightA, lightB}
	slices.Sort(expected)
	if members := groupMembers(t, persistence, 1, "room-1"); !slices.Equal(members, expected) {
		t.Errorf("members = %v, expected %v", members, expected)
	}

	// Re-posting with fewer devices removes the dropped member.
	unmapped, err = persistence.PostGroup(ctx, ingestmodels.IngestGroup{
		Name:                    "Living room",
		BridgeIdentifier:        "room-1",
		AdapterId:               1,
		DeviceBridgeIdentifiers: []string{"light-b"},
	})
	if err != nil {
		t.Fatalf("PostGroup returned an error: %v", err)
	}
	if len(unmapped) != 0 {
		t.Errorf("unmapped = %v, expected none", unmapped)
	}
	if members := groupMembers(t, persistence, 1, "room-1"); !slices.Equal(members, []int{lightB}) {
		t.Errorf("members = %v, expected [%d]", members, lightB)
	}
}

func TestPostGroupWithOnlyUnmappedDevicesIsStillCommitted(t *testing.T) {
	persistence := setupTestDB(t)
	ctx := context.Background()

	unmapped, err := persistence.PostGroup(ctx, ingestmodels.IngestGroup{
		Name:                    "Kitchen",
		BridgeIdentifier:        "room-2",
		AdapterId:               1,
		DeviceBridgeIdentifiers: []string{"not-yet-ingested"},
	})
	if err != nil {
		t.Fatalf("PostGroup returned an error: %v", err)
	}
	if !slices.Equal(unmapped, []string{"not-yet-ingested"}) {
		t.Errorf("unmapped = %v, expected [not-yet-ingested]", unmapped)
	}
	if members := groupMembers(t, persistence, 1, "room-2"); len(members) != 0 {
		t.Errorf("members = %v, expected none", members)
	}

	// Once the device shows up, the next group post maps it.
	light := seedDevice(t, persistence, 1, "not-yet-ingested")
	unmapped, err = persistence.PostGroup(ctx, ingestmodels.IngestGroup{
		Name:                    "Kitchen",
		BridgeIdentifier:        "room-2",
		AdapterId:               1,
		DeviceBridgeIdentifiers: []string{"not-yet-ingested"},
	})
	if err != nil {
		t.Fatalf("PostGroup returned an error: %v", err)
	}
	if len(unmapped) != 0 {
		t.Errorf("unmapped = %v, expected none", unmapped)
	}
	if members := groupMembers(t, persistence, 1, "room-2"); !slices.Equal(members, []int{light}) {
		t.Errorf("members = %v, expected [%d]", members, light)
	}
}
