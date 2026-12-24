package integration_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ai-gateway/internal/repository/dao"
	"ai-gateway/internal/repository/repositorytest"
)

func TestMonitoringQueriesAndIndex(t *testing.T) {
	db := repositorytest.NewMySQL(t)
	require.NoError(t, db.AutoMigrate(&dao.UsageLog{}))
	const idx = "idx_usage_channel_created"
	require.True(t, db.Migrator().HasIndex(&dao.UsageLog{}, idx))
	require.NoError(t, db.Migrator().DropIndex(&dao.UsageLog{}, idx))
	raw, err := os.ReadFile("../../scripts/mysql/032_monitoring.sql")
	require.NoError(t, err)
	require.NoError(t, db.Exec(string(raw)).Error)
	require.True(t, db.Migrator().HasIndex(&dao.UsageLog{}, idx))

	end := time.Now().Truncate(time.Second)
	start := end.Add(-time.Hour)
	first := 120
	logs := []dao.UsageLog{
		{CreatedAt: start, ChannelID: 9, Model: "example", ExecutionID: "first", FirstTokenMs: &first, LatencyMs: 300, StatusCode: 200, Failovers: 2, OutputTokens: 10, ErrorMessage: "private"},
		{CreatedAt: start.Add(time.Minute), ChannelID: 10, Model: "example", ExecutionID: "second", LatencyMs: 200, StatusCode: 502, OutputTokens: 1},
		{CreatedAt: end, ChannelID: 9, Model: "excluded", StatusCode: 200},
		{CreatedAt: start.Add(-time.Second), ChannelID: 9, Model: "excluded", StatusCode: 200},
	}
	require.NoError(t, db.Create(&logs).Error)
	repo := dao.NewMonitoringDAO(db)
	rows, err := repo.Requests(t.Context(), 9, start, end)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "first", rows[0].ExecutionID)
	require.Equal(t, 2, rows[0].Failovers)
	b, err := json.Marshal(rows)
	require.NoError(t, err)
	require.NotContains(t, string(b), "private")
	models, err := repo.Models(t.Context(), start, end)
	require.NoError(t, err)
	require.Len(t, models, 1)
	m := models[0]
	require.EqualValues(t, 2, m.Requests)
	require.EqualValues(t, 1, m.Successful)
	require.EqualValues(t, 1, m.Switches)
	require.EqualValues(t, 11, m.Output)
	require.EqualValues(t, 250, m.LatencyMs)
	require.NotNil(t, m.FirstMs)
	require.EqualValues(t, 120, *m.FirstMs)
}
