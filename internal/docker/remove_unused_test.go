package docker

import (
	"context"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func imageAged(id string, days int, tags ...string) image.Summary {
	return image.Summary{ID: id, RepoTags: tags, Created: time.Now().AddDate(0, 0, -days).Unix()}
}

func TestSelectUnusedImages(t *testing.T) {
	images := []image.Summary{
		imageAged("app1", 50, "reg:5000/app:1"),
		imageAged("app3", 1, "reg:5000/app:3"),
		imageAged("app2", 40, "reg:5000/app:2"),
		imageAged("db1", 90, "db:1"),
		imageAged("db0", 95, "db:0", "backup:0"),
		imageAged("used", 99, "db:old"),
		imageAged("dangling", 60, "<none>:<none>"),
		imageAged("fresh", 2),
	}
	used := map[string]bool{"used": true}
	pick := func(age time.Duration, keep int) []string {
		var ids []string
		for _, img := range selectUnusedImages(images, used, time.Now().Add(-age), keep) {
			ids = append(ids, img.ID)
		}
		return ids
	}
	const month = 30 * 24 * time.Hour

	assert.ElementsMatch(t, []string{"app1", "app2", "db1", "db0", "dangling"}, pick(month, 0), "age only")
	// db0 is second in "db" but the newest in "backup", so it stays.
	assert.ElementsMatch(t, []string{"app1", "app2", "dangling"}, pick(month, 1), "age and keep-last")
	assert.ElementsMatch(t, []string{"dangling", "fresh"}, pick(0, 5), "keep-last protects every tagged image")
}

func TestRemoveUnusedCmd_LimitsNeverForceOrPrune(t *testing.T) {
	cli := new(MockDockerClient)
	cli.On("ImageList", mock.Anything, mock.Anything).Return([]image.Summary{
		imageAged("old", 60, "app:1", "app:stable"), imageAged("new", 1, "app:2"),
	}, nil)
	cli.On("ContainerList", mock.Anything, mock.Anything).Return([]container.Summary{}, nil)
	for _, ref := range []string{"app:1", "app:stable"} {
		cli.On("ImageRemove", mock.Anything, ref, ImageRemoveOptions{PruneChildren: true}).Return([]image.DeleteResponse{}, nil).Once()
	}
	d := &DockerService{cli: cli}

	msg := d.RemoveUnusedCmd(context.Background(), "720h", 1)().(ImageRemoveMsg)
	assert.NoError(t, msg.Err)
	cli.AssertExpectations(t)
	cli.AssertNotCalled(t, "ImagesPrune", mock.Anything, mock.Anything)
}

func TestRemoveUnusedCmd_InvalidAgeRemovesNothing(t *testing.T) {
	cli := new(MockDockerClient) // any daemon call panics
	msg := (&DockerService{cli: cli}).RemoveUnusedCmd(context.Background(), "30 days", 0)().(ImageRemoveMsg)
	assert.Error(t, msg.Err)
}
