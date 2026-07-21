package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"audiobook/backend/internal/database"

	"github.com/gin-gonic/gin"
)

var modelRoles = map[string]map[string]bool{
	"tts": {"preset": true, "clone": true, "design": true},
	"asr": {"small": true, "medium": true},
}

var modelProviders = map[string]bool{
	"local": true, "dashscope": true, "openai": true, "generic": true,
}

func (a *API) listModelProfiles(c *gin.Context) {
	profiles, err := a.DB.ListModelProfiles()
	if err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(200, gin.H{"items": profiles, "restart_required": true})
}

func decodeModelProfile(c *gin.Context) (database.ModelProfile, error) {
	var profile database.ModelProfile
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&profile); err != nil {
		return profile, err
	}
	profile.Name = strings.TrimSpace(profile.Name)
	profile.Model = strings.TrimSpace(profile.Model)
	profile.APIURL = strings.TrimSpace(profile.APIURL)
	profile.LocalModel = strings.TrimSpace(profile.LocalModel)
	profile.LocalURL = strings.TrimSpace(profile.LocalURL)
	return profile, validateModelProfile(profile)
}

func validateModelProfile(profile database.ModelProfile) error {
	if profile.Name == "" || len([]rune(profile.Name)) > 100 {
		return fmt.Errorf("模型名称不能为空且不能超过 100 个字符")
	}
	roles, ok := modelRoles[profile.Kind]
	if !ok || !roles[profile.Role] {
		return fmt.Errorf("模型用途或角色无效")
	}
	if !modelProviders[profile.Provider] {
		return fmt.Errorf("接入方式无效")
	}
	if profile.Model == "" {
		return fmt.Errorf("模型 ID 不能为空")
	}
	if profile.Provider != "local" {
		parsed, err := url.ParseRequestURI(profile.APIURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("在线模型必须填写有效的 HTTP API 地址")
		}
		if profile.Provider == "generic" && (strings.TrimSpace(profile.RequestTemplate) == "" || strings.TrimSpace(profile.ResponsePath) == "") {
			return fmt.Errorf("通用 HTTP 模型必须填写请求模板和响应路径")
		}
		if profile.FallbackLocal && profile.LocalModel == "" {
			return fmt.Errorf("启用本地回落时必须填写对应角色的本地模型 ID")
		}
	}
	if profile.LocalURL != "" {
		parsed, err := url.ParseRequestURI(profile.LocalURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("本地 inference 地址无效")
		}
	}
	return nil
}

func (a *API) createModelProfile(c *gin.Context) {
	profile, err := decodeModelProfile(c)
	if err != nil {
		detail(c, 422, err.Error())
		return
	}
	profile.Active = false
	if err = a.DB.CreateModelProfile(&profile); err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(201, profile)
}

func (a *API) updateModelProfile(c *gin.Context) {
	profile, err := decodeModelProfile(c)
	if err != nil {
		detail(c, 422, err.Error())
		return
	}
	profile.ID = c.Param("id")
	if err = a.DB.UpdateModelProfile(profile); err != nil {
		handleErr(c, err)
		return
	}
	profiles, err := a.DB.ListModelProfiles()
	if err == nil {
		for _, item := range profiles {
			if item.ID == profile.ID {
				c.JSON(200, item)
				return
			}
		}
	}
	c.JSON(200, profile)
}

func (a *API) deleteModelProfile(c *gin.Context) {
	if err := a.DB.DeleteModelProfile(c.Param("id")); err != nil {
		handleErr(c, err)
		return
	}
	c.Status(204)
}

func (a *API) applyModelProfileHandler(c *gin.Context) {
	if err := a.DB.ActivateModelProfile(c.Param("id")); err != nil {
		handleErr(c, err)
		return
	}
	c.JSON(200, gin.H{"restart_required": true})
}
