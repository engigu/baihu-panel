package services

import (
	"errors"
	"strings"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/database"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/services/relation"
	"github.com/engigu/baihu-panel/internal/utils"

	"gorm.io/gorm"
)

type EnvService struct{}

var (
	ErrEmptySecretValue    = errors.New("机密值不能为空")
	ErrInvalidSecretName   = errors.New("新机密变量名只能包含字母、数字和下划线，且必须以字母或下划线开头")
	ErrDuplicateSecretName = errors.New("存在多个同名机密变量，请先清理重复项")
	ErrSecretTypeConflict  = errors.New("同名变量已存在且不是机密")
)

func NewEnvService() *EnvService {
	return &EnvService{}
}

func (es *EnvService) CreateEnvVar(name, value, remark, envType string, hidden, enabled bool, userID string) *models.EnvironmentVariable {
	if envType == constant.EnvTypeSecret {
		if encValue, err := utils.Encrypt(value); err == nil {
			value = encValue
		}
	}

	env := &models.EnvironmentVariable{
		ID:        utils.GenerateID(),
		Name:      name,
		Value:     models.BigText(value),
		Remark:    remark,
		Type:      envType,
		Hidden:    &hidden,
		Enabled:   &enabled,
		UserID:    userID,
		CreatedAt: models.Now(),
		UpdatedAt: models.Now(),
	}
	database.DB.Select("*").Create(env)
	return env
}

func (es *EnvService) GetEnvVarsByUserID(userID string) []models.EnvironmentVariable {
	var envs []models.EnvironmentVariable
	database.DB.Find(&envs)
	es.LoadEnvTags(envs)
	return envs
}

// GetFormattedEnvVarsByUserID 获取用户环境变量并格式化为 NAME=VALUE 格式（支持重名合并）
func (es *EnvService) GetFormattedEnvVarsByUserID(userID string) []string {
	envs := es.GetEnvVarsByUserID(userID)
	return es.formatEnvVars(envs)
}

func (es *EnvService) GetEnvVarsWithPagination(userID string, name string, envType string, tags string, page, pageSize int) ([]models.EnvironmentVariable, int64) {
	var envs []models.EnvironmentVariable
	var total int64

	query := database.DB.Model(&models.EnvironmentVariable{})
	if name != "" {
		query = query.Where("name LIKE ? OR remark LIKE ?", "%"+name+"%", "%"+name+"%")
	}
	if envType != "" {
		query = query.Where("type = ?", envType)
	}

	if tags != "" {
		tagList := strings.Split(tags, ",")
		var validTags []string
		for _, t := range tagList {
			t = strings.TrimSpace(t)
			if t != "" {
				validTags = append(validTags, t)
			}
		}
		if len(validTags) > 0 {
			var storageIDs []string
			database.DB.Model(&models.DataStorage{}).Where("type = ? AND name IN ?", constant.RelationTypeEnvTag, validTags).Pluck("id", &storageIDs)

			var envIDs []string
			if len(storageIDs) > 0 {
				database.DB.Model(&models.DataRelation{}).Where("type = ? AND relate_id IN ?", constant.RelationTypeEnvTag, storageIDs).Pluck("data_id", &envIDs)
			}

			if len(envIDs) > 0 {
				query = query.Where("id IN ?", envIDs)
			} else {
				query = query.Where("1 = 0")
			}
		}
	}

	query.Count(&total)
	query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&envs)
	es.LoadEnvTags(envs)
	return envs, total
}

func (es *EnvService) GetEnvVarByID(id string) *models.EnvironmentVariable {
	var env models.EnvironmentVariable
	res := database.DB.Where("id = ?", id).Limit(1).Find(&env)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil
	}
	envs := []models.EnvironmentVariable{env}
	es.LoadEnvTags(envs)
	return &envs[0]
}

func (es *EnvService) UpdateEnvVar(id string, name, value, remark, envType string, hidden, enabled bool) *models.EnvironmentVariable {
	var env models.EnvironmentVariable
	res := database.DB.Where("id = ?", id).Limit(1).Find(&env)
	if res.Error != nil || res.RowsAffected == 0 {
		return nil
	}

	if envType == constant.EnvTypeSecret && value != "********" && value != "" {
		if encValue, err := utils.Encrypt(value); err == nil {
			value = encValue
		}
	} else if envType == constant.EnvTypeSecret && (value == "********" || value == "") {
		// Keep the original encrypted value
		value = string(env.Value)
	}

	updates := map[string]interface{}{
		"name":    name,
		"value":   models.BigText(value),
		"remark":  remark,
		"type":    envType,
		"hidden":  &hidden,
		"enabled": &enabled,
	}
	database.DB.Model(&env).Updates(updates)
	return &env
}

func (es *EnvService) GetAssociatedTasks(id string) []models.Task {
	var associatedTasks []models.Task
	var taskIDs []string
	database.DB.Model(&models.DataRelation{}).Where("type = ? AND relate_id = ?", constant.RelationTypeTaskEnv, id).Pluck("data_id", &taskIDs)
	if len(taskIDs) > 0 {
		database.DB.Where("id IN ?", taskIDs).Find(&associatedTasks)
	}
	return associatedTasks
}

func (es *EnvService) DeleteEnvVar(id string, force bool) (bool, []models.Task) {
	associatedTasks := es.GetAssociatedTasks(id)

	if len(associatedTasks) > 0 && !force {
		return false, associatedTasks
	}

	if force {
		err := database.DB.Transaction(func(tx *gorm.DB) error {
			// Delete the relations mapping this env to any tasks
			if err := tx.Where("type = ? AND relate_id = ?", constant.RelationTypeTaskEnv, id).Delete(&models.DataRelation{}).Error; err != nil {
				return err
			}
			// Delete the env var
			if err := tx.Where("id = ?", id).Delete(&models.EnvironmentVariable{}).Error; err != nil {
				return err
			}
			return nil
		})
		if err == nil {
			relation.DataRelation.CleanRelations(id, constant.RelationTypeEnvTag)
			return true, nil
		}
		return false, nil
	}

	result := database.DB.Where("id = ?", id).Delete(&models.EnvironmentVariable{})
	if result.RowsAffected > 0 {
		relation.DataRelation.CleanRelations(id, constant.RelationTypeEnvTag)
		return true, nil
	}
	return false, nil
}

// GetEnvVarsByIDs 根据逗号分隔的ID字符串获取环境变量列表，返回 NAME=VALUE 格式
// 如果存在重名变量，会类似青龙面板一样使用 & 拼接
func (es *EnvService) GetEnvVarsByIDs(envIDs string) []string {
	if envIDs == "" {
		return nil
	}

	ids := splitEnvIDs(envIDs)
	var envs []models.EnvironmentVariable
	for _, id := range ids {
		env := es.GetEnvVarByID(id)
		if env != nil {
			envs = append(envs, *env)
		}
	}

	return es.formatEnvVars(envs)
}

// GetEnvVarsAndSecretsByIDs 根据逗号分隔的ID字符串获取环境变量列表和安全机密值列表
func (es *EnvService) GetEnvVarsAndSecretsByIDs(envIDs string) ([]string, []string) {
	if envIDs == "" {
		return nil, nil
	}

	ids := splitEnvIDs(envIDs)
	var envs []models.EnvironmentVariable
	for _, id := range ids {
		env := es.GetEnvVarByID(id)
		if env != nil {
			envs = append(envs, *env)
		}
	}

	return es.formatEnvVarsAndSecrets(envs)
}

// GetAllEnvVars获取系统中所有的环境变量，并按 NAME=VALUE 格式返回
func (es *EnvService) GetAllEnvVars() []string {
	var envs []models.EnvironmentVariable
	if err := database.DB.Find(&envs).Error; err != nil {
		return nil
	}
	return es.formatEnvVars(envs)
}

// GetAllEnvVarsAndSecrets 获取系统中所有的环境变量和安全机密值列表
func (es *EnvService) GetAllEnvVarsAndSecrets() ([]string, []string) {
	var envs []models.EnvironmentVariable
	if err := database.DB.Find(&envs).Error; err != nil {
		return nil, nil
	}
	return es.formatEnvVarsAndSecrets(envs)
}

// formatEnvVars 将环境变量列表格式化为 NAME=VALUE 数组，并处理重名合并 (过滤掉所有的 Secret)
func (es *EnvService) formatEnvVars(envs []models.EnvironmentVariable) []string {
	result, _ := es.formatEnvVarsInternal(envs, false)
	return result
}

// formatEnvVarsAndSecrets 将环境变量列表格式化为 NAME=VALUE 数组，并提取明文安全机密列表
func (es *EnvService) formatEnvVarsAndSecrets(envs []models.EnvironmentVariable) ([]string, []string) {
	return es.formatEnvVarsInternal(envs, true)
}

// formatEnvVarsInternal 统一合并并格式化环境变量，支持是否解析与提取 Secret
func (es *EnvService) formatEnvVarsInternal(envs []models.EnvironmentVariable, includeSecret bool) ([]string, []string) {
	if len(envs) == 0 {
		return nil, nil
	}

	type mergedEnv struct {
		name   string
		values []string
	}
	var mergedList []mergedEnv
	var secrets []string
	nameToIndex := make(map[string]int)

	for _, env := range envs {
		// 若环境变量被禁用，直接跳过不注入
		if !utils.DerefBool(env.Enabled, true) {
			continue
		}

		value := string(env.Value)
		if env.Type == constant.EnvTypeSecret {
			if !includeSecret {
				// 不包含机密时直接跳过 Secret
				continue
			}
			// 兼容历史未加密的明文机密：解密成功后使用明文，失败则按原样处理，
			// 但无论能否解密，都必须将最终生效值纳入脱敏列表，避免明文机密泄露到日志
			if decValue, err := utils.Decrypt(value); err == nil {
				value = decValue
			}
			if value != "" {
				secrets = append(secrets, value)
			}
		}

		if idx, ok := nameToIndex[env.Name]; ok {
			if value != "" {
				mergedList[idx].values = append(mergedList[idx].values, value)
			}
		} else {
			nameToIndex[env.Name] = len(mergedList)
			var values []string
			if value != "" {
				values = []string{value}
			}
			mergedList = append(mergedList, mergedEnv{
				name:   env.Name,
				values: values,
			})
		}
	}

	var result []string
	for _, item := range mergedList {
		// 多个值使用 & 拼接
		val := strings.Join(item.values, "&")
		result = append(result, item.name+"="+val)
	}
	return result, secrets
}

// splitEnvIDs 解析逗号分隔的ID字符串
func splitEnvIDs(envIDs string) []string {
	var ids []string
	for _, s := range strings.Split(envIDs, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			ids = append(ids, s)
		}
	}
	return ids
}

// SaveEnvTags 保存环境变量标签
func (es *EnvService) SaveEnvTags(envID string, tagsStr string) {
	database.DB.Where("data_id = ? AND type = ?", envID, constant.RelationTypeEnvTag).Delete(&models.DataRelation{})
	if tagsStr == "" {
		return
	}
	tags := strings.Split(tagsStr, ",")
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		var storage models.DataStorage
		res := database.DB.Where("type = ? AND name = ?", constant.RelationTypeEnvTag, tag).Limit(1).Find(&storage)
		if res.RowsAffected == 0 {
			storage = models.DataStorage{
				ID:        utils.GenerateID(),
				Type:      constant.RelationTypeEnvTag,
				Name:      tag,
				CreatedAt: models.Now(),
				UpdatedAt: models.Now(),
			}
			database.DB.Create(&storage)
		}
		relation := models.DataRelation{
			ID:        utils.GenerateID(),
			DataID:    envID,
			RelateID:  storage.ID,
			Type:      constant.RelationTypeEnvTag,
			CreatedAt: models.Now(),
			UpdatedAt: models.Now(),
		}
		database.DB.Create(&relation)
	}
}

// LoadEnvTags 为环境变量列表加载标签
func (es *EnvService) LoadEnvTags(envs []models.EnvironmentVariable) {
	if len(envs) == 0 {
		return
	}
	envIDs := make([]string, len(envs))
	for i, e := range envs {
		envIDs[i] = e.ID
	}

	tagsMap := relation.DataRelation.LoadTags(envIDs, constant.RelationTypeEnvTag)

	for i, e := range envs {
		if tags, ok := tagsMap[e.ID]; ok {
			envs[i].Tags = strings.Join(tags, ",")
		} else {
			envs[i].Tags = ""
		}
	}
}

// GetAllEnvTags 获取全局环境变量标签
func (es *EnvService) GetAllEnvTags() ([]string, error) {
	return relation.DataRelation.GetAllTags(constant.RelationTypeEnvTag)
}

// CleanEnvTags 删除环境变量时清理关联标签记录及孤儿标签
func (es *EnvService) CleanEnvTags(id string) {
	relation.DataRelation.CleanRelations(id, constant.RelationTypeEnvTag)
}

// CreateEnvVarWithTags 创建环境变量并保存标签，同时广播通知所有在线 Agent
func (es *EnvService) CreateEnvVarWithTags(name, value, remark, envType string, hidden, enabled bool, userID string, tags string) *models.EnvironmentVariable {
	envVar := es.CreateEnvVar(name, value, remark, envType, hidden, enabled, userID)
	if envVar != nil {
		relation.DataRelation.SaveTags(envVar.ID, constant.RelationTypeEnvTag, tags)
		envVar.Tags = tags
		GetAgentWSManager().BroadcastTasksToAll()
	}
	return envVar
}

// UpdateEnvVarWithTags 更新环境变量并保存标签，同时广播通知所有在线 Agent
func (es *EnvService) UpdateEnvVarWithTags(id, name, value, remark, envType string, hidden, enabled bool, tags string) *models.EnvironmentVariable {
	envVar := es.UpdateEnvVar(id, name, value, remark, envType, hidden, enabled)
	if envVar != nil {
		relation.DataRelation.SaveTags(envVar.ID, constant.RelationTypeEnvTag, tags)
		envVar.Tags = tags
		GetAgentWSManager().BroadcastTasksToAll()
	}
	return envVar
}

// DeleteEnvVarWithBroadcast 删除环境变量并广播通知所有在线 Agent
func (es *EnvService) DeleteEnvVarWithBroadcast(id string, force bool) (bool, []models.Task) {
	success, tasks := es.DeleteEnvVar(id, force)
	if success {
		GetAgentWSManager().BroadcastTasksToAll()
	}
	return success, tasks
}

// GetDefaultAdminUserID 获取默认管理员用户 ID
func (es *EnvService) GetDefaultAdminUserID() string {
	var adminUser models.User
	res := database.DB.Where("role = ?", constant.AdminRole).Limit(1).Find(&adminUser)
	if res.Error == nil && res.RowsAffected > 0 {
		return adminUser.ID
	}
	return "admin"
}

// SetOrUpdateEnvVar 智能设置环境变量：如果存在同名变量则更新，否则自动创建，且自动保存标签并广播通知 Agent
func (es *EnvService) SetOrUpdateEnvVar(name, value, remark, envType string, hidden, enabled bool, userID string, tags string) (*models.EnvironmentVariable, bool) {
	if userID == "" {
		userID = es.GetDefaultAdminUserID()
	}
	var existing models.EnvironmentVariable
	res := database.DB.Where("name = ?", name).Limit(1).Find(&existing)
	if res.Error == nil && res.RowsAffected > 0 {
		updated := es.UpdateEnvVarWithTags(existing.ID, name, value, remark, envType, hidden, enabled, tags)
		return updated, false // false 表示是更新
	}
	created := es.CreateEnvVarWithTags(name, value, remark, envType, hidden, enabled, userID, tags)
	return created, true // true 表示是新建
}

// HasCrossTypeConflict 检查是否存在跨类型（normal 与 secret）的同名环境变量
func (es *EnvService) HasCrossTypeConflict(name, envType, excludeID string) bool {
	if strings.TrimSpace(name) == "" {
		return false
	}
	if envType == "" {
		envType = constant.EnvTypeNormal
	}
	var count int64
	query := database.DB.Model(&models.EnvironmentVariable{}).
		Where("name = ? AND type <> ?", name, envType)
	if excludeID != "" {
		query = query.Where("id <> ?", excludeID)
	}
	query.Count(&count)
	return count > 0
}

func (es *EnvService) UpsertSecretByName(userID, name, value, remark, tags string, enabled bool) (*models.EnvironmentVariable, bool, error) {
	if value == "" {
		return nil, false, ErrEmptySecretValue
	}

	var existingEnvs []models.EnvironmentVariable
	if err := database.DB.Where("user_id = ? AND name = ?", userID, name).Find(&existingEnvs).Error; err != nil {
		return nil, false, err
	}
	if len(existingEnvs) > 1 {
		return nil, false, ErrDuplicateSecretName
	}

	if len(existingEnvs) == 1 {
		existing := &existingEnvs[0]
		if existing.Type != constant.EnvTypeSecret {
			return nil, false, ErrSecretTypeConflict
		}
		updated := es.UpdateEnvVarWithTags(
			existing.ID,
			name,
			value,
			remark,
			constant.EnvTypeSecret,
			utils.DerefBool(existing.Hidden, true),
			enabled,
			tags,
		)
		if updated == nil {
			return nil, false, errors.New("机密变量更新失败")
		}
		return updated, false, nil
	}

	if !isValidSecretEnvName(name) {
		return nil, false, ErrInvalidSecretName
	}

	created := es.CreateEnvVarWithTags(
		name,
		value,
		remark,
		constant.EnvTypeSecret,
		true,
		enabled,
		userID,
		tags,
	)
	if created == nil {
		return nil, false, errors.New("机密变量创建失败")
	}
	return created, true, nil
}

func isValidSecretEnvName(name string) bool {
	if name == "" {
		return false
	}
	for index, char := range name {
		switch {
		case char >= 'A' && char <= 'Z', char >= 'a' && char <= 'z', char == '_':
		case char >= '0' && char <= '9' && index > 0:
		default:
			return false
		}
	}
	return true
}
