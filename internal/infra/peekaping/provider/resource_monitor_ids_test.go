package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"

	"github.com/ainsleydev/webkit/internal/infra/peekaping"
)

func strs(ids ...string) []types.String {
	out := make([]types.String, len(ids))
	for i, id := range ids {
		out[i] = types.StringValue(id)
	}
	return out
}

func TestOrderedIDs(t *testing.T) {
	t.Parallel()

	tt := map[string]struct {
		prior []types.String
		api   []string
		want  []types.String
	}{
		"Reversed by API keeps prior order": {
			prior: strs("61", "ac", "dd"),
			api:   []string{"dd", "ac", "61"},
			want:  strs("61", "ac", "dd"),
		},
		"Same order unchanged": {
			prior: strs("61", "ac"),
			api:   []string{"61", "ac"},
			want:  strs("61", "ac"),
		},
		"Case differences keep prior": {
			prior: strs("AC", "DD"),
			api:   []string{"dd", "ac"},
			want:  strs("AC", "DD"),
		},
		"Duplicates in prior keep prior": {
			prior: strs("ac", "ac"),
			api:   []string{"ac"},
			want:  strs("ac", "ac"),
		},
		"Extra ID from API uses API order": {
			prior: strs("61", "ac"),
			api:   []string{"dd", "ac", "61"},
			want:  strs("dd", "ac", "61"),
		},
		"Missing ID from API uses API order": {
			prior: strs("61", "ac", "dd"),
			api:   []string{"ac", "61"},
			want:  strs("ac", "61"),
		},
		"Different ID uses API order": {
			prior: strs("61", "ac"),
			api:   []string{"ac", "dd"},
			want:  strs("ac", "dd"),
		},
		"Null prior uses API order": {
			prior: nil,
			api:   []string{"ac", "61"},
			want:  strs("ac", "61"),
		},
		"Null element in prior uses API order": {
			prior: []types.String{types.StringValue("61"), types.StringNull()},
			api:   []string{"ac", "61"},
			want:  strs("ac", "61"),
		},
		"Unknown element in prior uses API order": {
			prior: []types.String{types.StringValue("61"), types.StringUnknown()},
			api:   []string{"ac", "61"},
			want:  strs("ac", "61"),
		},
		"Both empty": {
			prior: []types.String{},
			api:   []string{},
			want:  []types.String{},
		},
		"Null prior and nil API": {
			prior: nil,
			api:   nil,
			want:  []types.String{},
		},
	}

	for name, test := range tt {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := orderedIDs(test.prior, test.api)
			assert.Equal(t, test.want, got)
		})
	}
}

func TestSetModelFromMonitor_IDsAndPushToken(t *testing.T) {
	t.Parallel()

	monitor := func(pushToken string) *peekaping.Monitor {
		return &peekaping.Monitor{
			ID:              "m1",
			Name:            "Backup - Database",
			Type:            "push",
			PushToken:       pushToken,
			TagIDs:          []string{"dd", "ac", "61"},
			NotificationIDs: []string{"n2", "n1"},
		}
	}

	prior := func() monitorResourceModel {
		return monitorResourceModel{
			PushToken:       types.StringValue("token"),
			TagIDs:          strs("61", "ac", "dd"),
			NotificationIDs: strs("n1", "n2"),
		}
	}

	t.Run("Create and read keep prior order", func(t *testing.T) {
		t.Parallel()

		got := prior()
		setModelFromMonitor(t.Context(), &got, monitor("token"))
		assert.Equal(t, strs("61", "ac", "dd"), got.TagIDs)
		assert.Equal(t, strs("n1", "n2"), got.NotificationIDs)
	})

	t.Run("Update keeps prior order", func(t *testing.T) {
		t.Parallel()

		got := prior()
		state := prior()
		setModelFromMonitorWithState(&got, monitor("token"), &state)
		assert.Equal(t, strs("61", "ac", "dd"), got.TagIDs)
		assert.Equal(t, strs("n1", "n2"), got.NotificationIDs)
	})

	t.Run("Missing push token keeps prior value", func(t *testing.T) {
		t.Parallel()

		got := prior()
		setModelFromMonitor(t.Context(), &got, monitor(""))
		assert.Equal(t, types.StringValue("token"), got.PushToken)

		got = prior()
		state := prior()
		setModelFromMonitorWithState(&got, monitor(""), &state)
		assert.Equal(t, types.StringValue("token"), got.PushToken)
	})

	t.Run("Returned push token is used", func(t *testing.T) {
		t.Parallel()

		got := prior()
		setModelFromMonitor(t.Context(), &got, monitor("rotated"))
		assert.Equal(t, types.StringValue("rotated"), got.PushToken)
	})

	t.Run("Missing push token with no prior stays null", func(t *testing.T) {
		t.Parallel()

		got := monitorResourceModel{PushToken: types.StringNull()}
		setModelFromMonitor(t.Context(), &got, monitor(""))
		assert.True(t, got.PushToken.IsNull())
	})
}
