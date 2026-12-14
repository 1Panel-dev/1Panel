package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/1Panel-dev/1Panel/agent/app/model"
	"github.com/1Panel-dev/1Panel/agent/app/task"
	"github.com/1Panel-dev/1Panel/agent/global"
	"github.com/1Panel-dev/1Panel/agent/i18n"
	"github.com/1Panel-dev/1Panel/agent/utils/docker"
	"github.com/1Panel-dev/1Panel/agent/utils/dockerhub"
	"github.com/1Panel-dev/1Panel/agent/utils/req_helper"
	"github.com/docker/cli/cli/config"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/client"
	"github.com/docker/docker/errdefs"
	ocispec "github.com/opencontainers/image-spec/specs-go/v1"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const imageCheckUpdateSetting = "ContainerImageUpdateEnabled"

type ImageCheckUpdateStatus struct {
	TaskID  string `json:"taskID"`
	Enabled bool   `json:"enabled"`
	Running bool   `json:"running"`
	Checked int    `json:"checked"`
	Updates int    `json:"updates"`
	Failed  int    `json:"failed"`
	Skipped int    `json:"skipped"`
	Error   string `json:"error"`

	FinishedAt int64 `json:"finishedAt"`
}

var imageCheckUpdateState struct {
	sync.Mutex
	status ImageCheckUpdateStatus
}

func GetContainerImageCheckUpdateStatus() (ImageCheckUpdateStatus, error) {
	var setting model.Setting
	if err := global.DB.Where("key = ?", imageCheckUpdateSetting).First(&setting).Error; err != nil {
		return ImageCheckUpdateStatus{}, err
	}
	imageCheckUpdateState.Lock()
	defer imageCheckUpdateState.Unlock()
	status := imageCheckUpdateState.status
	status.Enabled = setting.Value == "Enable"
	return status, nil
}
func SetContainerImageCheckUpdateSchedule(enabled bool) error {
	value := "Disable"
	if enabled {
		value = "Enable"
	}
	return global.DB.Model(&model.Setting{}).Where("key = ?", imageCheckUpdateSetting).Update("value", value).Error
}

// StartContainerImageCheckUpdate coalesces manual and scheduled runs on this node.
func StartContainerImageCheckUpdate() (string, error) {
	imageCheckUpdateState.Lock()
	defer imageCheckUpdateState.Unlock()
	if imageCheckUpdateState.status.Running {
		return imageCheckUpdateState.status.TaskID, nil
	}
	taskItem, err := task.NewTask(i18n.GetMsgByKey("ContainerImageCheckUpdate"), task.TaskScan, task.TaskScopeImage, "", 0)
	if err != nil {
		return "", err
	}
	// Persist before returning the ID so the log drawer can immediately find it.
	if err := global.TaskDB.Save(taskItem.Task).Error; err != nil {
		_ = taskItem.Logger.Out.(io.Closer).Close()
		taskItem.DeleteLogFile()
		if cancel, ok := global.LoadTaskCancel(taskItem.TaskID); ok {
			cancel()
		}
		global.RemoveTaskCancel(taskItem.TaskID)
		return "", err
	}
	imageCheckUpdateState.status = ImageCheckUpdateStatus{Running: true, TaskID: taskItem.TaskID}
	go func() {
		result := ImageCheckUpdateStatus{TaskID: taskItem.TaskID}
		defer func() {
			result.FinishedAt = time.Now().UnixMilli()
			imageCheckUpdateState.Lock()
			imageCheckUpdateState.status = result
			imageCheckUpdateState.Unlock()
		}()
		// The action owns its deadline so the task runner waits for cleanup and logs.
		taskItem.AddSubTaskWithOps(i18n.GetMsgByKey("ContainerImageCheckUpdate"), func(t *task.Task) (err error) {
			defer func() {
				if recovered := recover(); recovered != nil {
					err = fmt.Errorf("image update check failed: %v", recovered)
				}
				t.Log(i18n.GetMsgWithMap("ContainerImageCheckSummary", map[string]interface{}{
					"checked": result.Checked, "updates": result.Updates, "failed": result.Failed, "skipped": result.Skipped,
				}))
			}()
			ctx, cancel := context.WithTimeout(t.TaskCtx, 30*time.Minute)
			defer cancel()
			if err = runContainerImageCheckUpdate(ctx, &result, t.Log); err != nil {
				return err
			}
			if result.Failed > 0 {
				return fmt.Errorf("%s", i18n.GetMsgWithMap("ContainerImageCheckFailures", map[string]interface{}{"count": result.Failed}))
			}
			return nil
		}, nil, 0, 0)
		if err := taskItem.Execute(); err != nil {
			result.Error = err.Error()
			global.LOG.Errorf("container image check: %s", err)
		}
	}()
	return taskItem.TaskID, nil
}

// These caches live only for one check. Remote results do not depend on a
// container's local image ID, which is compared separately for every baseline.
type imageCheckUpdateRepository struct {
	client     imageCheckUpdateHubClient
	err        error
	tags       []string
	tagsLoaded bool
	tagsErr    error
}
type imageCheckUpdateTargetKey struct {
	mirror, repository, tag string
	platform                dockerhub.Platform
}
type imageCheckUpdateTargetResult struct {
	target     dockerhub.Target
	compatible bool
	err        error
}
type imageCheckUpdateResult struct {
	record model.ContainerImageCheckUpdate
	err    error
}
type imageCheckUpdateCache struct {
	username, password string
	httpClient         *http.Client
	mirrors            []string
	selectedMirror     string
	hubErr             error
	repositories       map[string]*imageCheckUpdateRepository
	targets            map[imageCheckUpdateTargetKey]imageCheckUpdateTargetResult
}

func runContainerImageCheckUpdate(ctx context.Context, result *ImageCheckUpdateStatus, logger func(string)) error {
	log := func(key string, values map[string]interface{}) {
		if logger != nil {
			logger(i18n.GetMsgWithMap(key, values))
		}
	}
	cli, err := newImageCheckUpdateDockerClient()
	if err != nil {
		return err
	}
	defer cli.Close()
	containers, err := cli.ContainerList(ctx, container.ListOptions{All: true})
	if err != nil {
		return err
	}
	log("ContainerImageCheckScope", map[string]interface{}{"count": len(containers)})
	stopped := func(reason string, remaining int) error {
		return errors.New(i18n.GetMsgWithMap("ContainerImageCheckStopped", map[string]interface{}{
			"reason": i18n.GetMsgByKey(reason), "remaining": remaining,
		}))
	}
	cache := imageCheckUpdateCache{repositories: map[string]*imageCheckUpdateRepository{}, targets: map[imageCheckUpdateTargetKey]imageCheckUpdateTargetResult{}}
	if info, err := cli.Info(ctx); err == nil && info.RegistryConfig != nil {
		for _, raw := range info.RegistryConfig.Mirrors {
			mirror := strings.TrimRight(raw, "/")
			if !slices.Contains(cache.mirrors, mirror) {
				cache.mirrors = append(cache.mirrors, mirror)
			}
		}
	}
	hadMirrors := len(cache.mirrors) > 0
	cache.httpClient, cache.hubErr = req_helper.NewRuntimeHTTPClient(false)
	if cache.hubErr != nil {
		if !errors.Is(cache.hubErr, req_helper.ErrProxyRequired) {
			return cache.hubErr
		}
		if len(cache.mirrors) == 0 {
			return stopped("ErrImageCheckProxyInvalid", len(containers))
		}
	} else {
		defer cache.httpClient.CloseIdleConnections()
	}
	// Load old results once, rather than issuing one SELECT for every failed check.
	var previousRows []model.ContainerImageCheckUpdate
	if err := global.DB.WithContext(ctx).Find(&previousRows).Error; err != nil {
		return err
	}
	previous := make(map[string]model.ContainerImageCheckUpdate, len(previousRows))
	for _, row := range previousRows {
		previous[row.ContainerID] = row
	}
	cfg := config.LoadDefaultConfigFile(io.Discard)
	if cfg != nil {
		for _, host := range []string{"https://index.docker.io/v1/", "docker.io", "registry-1.docker.io"} {
			auth, e := cfg.GetAuthConfig(host)
			if e == nil && auth.Username != "" {
				cache.username, cache.password = auth.Username, auth.Password
				break
			}
		}
	}
	checks := map[string]imageCheckUpdateResult{}
	ids := make([]string, 0, len(containers))
	names := make(map[string]string, len(containers))
	pending := make([]model.ContainerImageCheckUpdate, 0, 100)
	var stopReason string
	for _, item := range containers {
		if ctx.Err() != nil {
			break
		}
		ids = append(ids, item.ID)
		name := item.ID
		if len(item.Names) > 0 {
			name = strings.TrimPrefix(item.Names[0], "/")
		}
		names[item.ID] = name
		log("ContainerImageCheckItem", map[string]interface{}{"name": name, "image": item.Image})
		imageName := item.Image
		if strings.HasPrefix(imageName, "sha256:") {
			current, err := cli.ContainerInspect(ctx, item.ID)
			if err != nil && !errdefs.IsNotFound(err) {
				return errors.Join(err, saveContainerImageCheckUpdates(ctx, cli, pending, names, result, log))
			}
			if err == nil && current.Image == item.ImageID && current.Config != nil {
				imageName = current.Config.Image
				item.ImageManifestDescriptor = current.ImageManifestDescriptor
			}
		}
		repository, tag, supported := dockerhub.Reference(imageName)
		key := repository + ":" + tag + "@" + item.ImageID
		if item.ImageManifestDescriptor != nil {
			key += "@" + item.ImageManifestDescriptor.Digest.String()
		}
		entry, found := checks[key]
		if !found {
			previousMirror := cache.selectedMirror
			entry.record, entry.err = checkContainerImageUpdate(ctx, cli, item, repository, tag, supported, &cache)
			if previousMirror != cache.selectedMirror {
				log("ContainerImageCheckUsingMirror", map[string]interface{}{"mirror": cache.selectedMirror})
			}
			checks[key] = entry
		}
		record := entry.record
		record.ContainerID, record.ImageName = item.ID, imageName
		if entry.err != nil {
			if ctx.Err() != nil && errors.Is(entry.err, ctx.Err()) {
				break
			}
			record.CheckStatus, record.CheckError = "failed", entry.err.Error()
			switch {
			case hadMirrors && len(cache.mirrors) == 0 && cache.hubErr != nil:
				stopReason = "ErrImageCheckSourcesUnavailable"
			case len(cache.mirrors) == 0 && errors.Is(entry.err, dockerhub.ErrRegistryUnreachable):
				stopReason = "ErrImageCheckRegistryUnreachable"
			case len(cache.mirrors) == 0 && errors.Is(entry.err, dockerhub.ErrRegistryUnavailable):
				stopReason = "ErrImageCheckRegistryUnavailable"
			case errors.Is(entry.err, dockerhub.ErrRateLimited):
				stopReason = "ErrImageCheckRateLimited"
			}
			old := previous[item.ID]
			if old.ImageID == item.ImageID && old.ImageName == imageName {
				record.LatestVersion, record.TargetImage, record.TargetImageID, record.HasUpdate = old.LatestVersion, old.TargetImage, old.TargetImageID, old.HasUpdate
			}
		}
		pending = append(pending, record)
		if stopReason != "" {
			break
		}
		if len(pending) == 100 {
			if err := saveContainerImageCheckUpdates(ctx, cli, pending, names, result, log); err != nil {
				return err
			}
			pending = pending[:0]
		}
	}
	if err := saveContainerImageCheckUpdates(ctx, cli, pending, names, result, log); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if stopReason != "" {
		return stopped(stopReason, len(containers)-len(ids))
	}
	query := global.DB.WithContext(ctx).Where("1 = 1")
	if len(ids) > 0 {
		query = query.Where("container_id NOT IN ?", ids)
	}
	return query.Delete(&model.ContainerImageCheckUpdate{}).Error
}

func checkContainerImageUpdate(ctx context.Context, cli imageCheckUpdateDockerClient, item container.Summary, repository, tag string, supported bool, cache *imageCheckUpdateCache) (model.ContainerImageCheckUpdate, error) {
	record := model.ContainerImageCheckUpdate{ImageID: item.ImageID, ImageName: item.Image, CheckStatus: "success", CheckedAt: time.Now()}
	if !supported {
		record.CheckStatus = "skipped"
		return record, nil
	}
	inspected, err := cli.ImageInspect(ctx, item.ImageID)
	if err != nil {
		return record, err
	}
	platform := dockerhub.Platform{OS: inspected.Os, Architecture: inspected.Architecture, Variant: inspected.Variant}
	manifest := item.ImageManifestDescriptor
	if manifest != nil && manifest.Platform != nil {
		platform = dockerhub.Platform{OS: manifest.Platform.OS, Architecture: manifest.Platform.Architecture, Variant: manifest.Platform.Variant}
	}

	var target dockerhub.Target
	var currentTagOnly bool
	if cache.hubErr == nil {
		target, currentTagOnly, err = cache.resolveHub(ctx, repository, tag, platform)
		if err != nil {
			if ctx.Err() != nil || !isRegistryUnavailable(err) {
				return record, errors.Join(err, ctx.Err())
			}
			cache.hubErr = err
		}
	}
	if cache.hubErr != nil {
		if len(cache.mirrors) == 0 {
			return record, cache.hubErr
		}
		target, err = cache.resolveMirrors(ctx, repository, tag, platform)
		if err != nil {
			return record, err
		}
	}
	record.LatestVersion = target.Tag
	record.TargetImage = "docker.io/" + repository + ":" + target.Tag
	record.TargetImageID = target.ConfigDigest
	sameImage := inspected.ID == target.ConfigDigest
	if inspected.Descriptor != nil {
		if target.ReferenceDigest == "" {
			return record, fmt.Errorf("registry manifest response is missing its digest")
		}
		record.TargetImageID = target.ReferenceDigest
		sameImage = inspected.ID == target.ReferenceDigest || inspected.ID == target.Digest
		if !sameImage && target.Tag == tag {
			switch {
			case manifest != nil && manifest.Digest != "" && target.Digest != "":
				sameImage = manifest.Digest.String() == target.Digest
			case inspected.Descriptor.MediaType == ocispec.MediaTypeImageManifest || inspected.Descriptor.MediaType == "application/vnd.docker.distribution.manifest.v2+json":
				sameImage = inspected.Descriptor.Digest.String() == target.Digest
			default:
				return record, errors.New("cannot determine the running platform's manifest digest")
			}
		}
	}
	if cache.hubErr != nil {
		record.CheckStatus = "mirror_matches"
		if !sameImage {
			record.CheckStatus = "mirror_differs"
		}
		return record, nil
	}
	if currentTagOnly {
		record.CheckStatus = "current_tag"
	}
	record.HasUpdate = target.Tag != tag || !sameImage
	return record, nil
}

func isRegistryUnavailable(err error) bool {
	return errors.Is(err, dockerhub.ErrRegistryUnreachable) || errors.Is(err, dockerhub.ErrRegistryUnavailable)
}

func (cache *imageCheckUpdateCache) resolveHub(ctx context.Context, repository, tag string, platform dockerhub.Platform) (target dockerhub.Target, currentTagOnly bool, err error) {
	repo := cache.repositories[repository]
	if repo == nil {
		repo = &imageCheckUpdateRepository{}
		repo.client, repo.err = newImageCheckUpdateHubClient(ctx, repository, cache.username, cache.password, cache.httpClient)
		cache.repositories[repository] = repo
	}
	if repo.err != nil {
		return target, false, repo.err
	}
	if dockerhub.NeedsTags(tag) {
		if !repo.tagsLoaded {
			repo.tags, repo.tagsErr = repo.client.Tags(ctx)
			repo.tagsLoaded = true
		}
		if isRegistryUnavailable(repo.tagsErr) || errors.Is(repo.tagsErr, dockerhub.ErrRateLimited) || ctx.Err() != nil {
			return target, false, errors.Join(repo.tagsErr, ctx.Err())
		}
		currentTagOnly = repo.tagsErr != nil
	}
	for _, candidate := range dockerhub.Candidates(tag, repo.tags) {
		if currentTagOnly && candidate != tag {
			continue
		}
		key := imageCheckUpdateTargetKey{repository: repository, tag: candidate, platform: platform}
		remote, loaded := cache.targets[key]
		if !loaded {
			remote.target, remote.compatible, remote.err = repo.client.Resolve(ctx, candidate, platform)
			cache.targets[key] = remote
		}
		if remote.err != nil {
			if candidate == tag || isRegistryUnavailable(remote.err) || errors.Is(remote.err, dockerhub.ErrRateLimited) || ctx.Err() != nil {
				return target, false, remote.err
			}
			if !errors.Is(remote.err, dockerhub.ErrTagNotFound) {
				currentTagOnly = true
			}
			continue
		}
		if remote.compatible {
			return remote.target, currentTagOnly, nil
		}
	}
	return target, false, fmt.Errorf("no compatible image for %s/%s", platform.OS, platform.Architecture)
}

func (cache *imageCheckUpdateCache) resolveMirrors(ctx context.Context, repository, tag string, platform dockerhub.Platform) (dockerhub.Target, error) {
	var lastErr error
	for len(cache.mirrors) > 0 && ctx.Err() == nil {
		mirror := cache.mirrors[0]
		key := imageCheckUpdateTargetKey{mirror: mirror, repository: repository, tag: tag, platform: platform}
		remote, loaded := cache.targets[key]
		if !loaded {
			remote.target, remote.compatible, remote.err = dockerhub.ResolveMirror(ctx, mirror, repository, tag, platform)
			cache.targets[key] = remote
		}
		if ctx.Err() != nil {
			return dockerhub.Target{}, ctx.Err()
		}
		if isRegistryUnavailable(remote.err) || errors.Is(remote.err, dockerhub.ErrRateLimited) {
			lastErr = remote.err
			cache.mirrors = cache.mirrors[1:]
			continue
		}
		cache.selectedMirror = mirror
		if remote.err != nil {
			return dockerhub.Target{}, remote.err
		}
		if !remote.compatible {
			return dockerhub.Target{}, fmt.Errorf("no compatible image for %s/%s", platform.OS, platform.Architecture)
		}
		return remote.target, nil
	}
	return dockerhub.Target{}, errors.Join(cache.hubErr, lastErr, ctx.Err())
}

// Revalidate immediately before each small write batch. Never hold a database
// transaction open while waiting for Docker or Docker Hub.
func saveContainerImageCheckUpdates(ctx context.Context, cli imageCheckUpdateDockerClient, pending []model.ContainerImageCheckUpdate, names map[string]string, result *ImageCheckUpdateStatus, log func(string, map[string]interface{})) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	records := make([]model.ContainerImageCheckUpdate, 0, len(pending))
	for _, record := range pending {
		current, err := cli.ContainerInspect(ctx, record.ContainerID)
		if err != nil && !errdefs.IsNotFound(err) {
			return err
		}
		if err != nil || current.Image != record.ImageID {
			result.Skipped++
			log("ContainerImageCheckChanged", map[string]interface{}{"name": names[record.ContainerID]})
			continue
		}
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil
	}
	if err := global.DB.WithContext(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(&records, 100).Error; err != nil {
		return err
	}
	// Count and announce only results that were successfully persisted.
	for _, record := range records {
		values := map[string]interface{}{"name": names[record.ContainerID], "image": record.ImageName}
		switch record.CheckStatus {
		case "failed":
			result.Failed++
			values["error"] = record.CheckError
			log("ContainerImageCheckFailed", values)
		case "skipped":
			result.Skipped++
			log("ContainerImageCheckSkipped", values)
		case "mirror_differs":
			result.Checked++
			log("ContainerImageCheckMirrorDiffers", values)
		case "mirror_matches":
			result.Checked++
			log("ContainerImageCheckMirrorMatches", values)
		default:
			result.Checked++
			if record.CheckStatus == "current_tag" {
				log("ContainerImageCheckCurrentTagOnly", values)
			}
			if record.HasUpdate {
				result.Updates++
				values["target"] = record.TargetImage
				log("ContainerImageCheckAvailable", values)
			} else if record.CheckStatus != "current_tag" {
				log("ContainerImageCheckCurrent", values)
			}
		}
	}
	return nil
}

// sameContainerImage guards cached results after external image changes.
func sameContainerImage(stored, displayed string) bool {
	return strings.TrimPrefix(stored, "sha256:") == strings.TrimPrefix(displayed, "sha256:")
}

// Reconcile only after Docker confirms the replacement container uses the target.
func reconcileContainerImageCheckUpdate(oldID, newID, imageID, imageName string) error {
	return global.DB.Transaction(func(tx *gorm.DB) error {
		var previous model.ContainerImageCheckUpdate
		if err := tx.Where("container_id = ?", oldID).Find(&previous).Error; err != nil {
			return err
		}
		if previous.ContainerID == "" {
			return nil
		}
		if err := tx.Where("container_id = ?", oldID).Delete(&model.ContainerImageCheckUpdate{}).Error; err != nil {
			return err
		}
		repository, tag, supported := dockerhub.Reference(imageName)
		if !supported || previous.CheckStatus == "failed" || previous.TargetImageID != imageID || previous.TargetImage != "docker.io/"+repository+":"+tag {
			return nil
		}
		previous.ContainerID = newID
		previous.ImageID = imageID
		previous.ImageName = imageName
		previous.HasUpdate = false
		if previous.CheckStatus == "mirror_differs" {
			previous.CheckStatus = "mirror_matches"
		}
		previous.CheckError = ""
		previous.CheckedAt = time.Now()
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&previous).Error
	})
}

type imageCheckUpdateDockerClient interface {
	Info(context.Context) (system.Info, error)
	ContainerList(context.Context, container.ListOptions) ([]container.Summary, error)
	ContainerInspect(context.Context, string) (container.InspectResponse, error)
	ImageInspect(context.Context, string, ...client.ImageInspectOption) (image.InspectResponse, error)
	Close() error
}
type imageCheckUpdateHubClient interface {
	Tags(context.Context) ([]string, error)
	Resolve(context.Context, string, dockerhub.Platform) (dockerhub.Target, bool, error)
}

var newImageCheckUpdateDockerClient = func() (imageCheckUpdateDockerClient, error) { return docker.NewDockerClient() }
var newImageCheckUpdateHubClient = func(ctx context.Context, repository, username, password string, httpClient *http.Client) (imageCheckUpdateHubClient, error) {
	return dockerhub.New(ctx, repository, username, password, httpClient)
}
