/**
 * 路由:资产路由
 * @author: sun977
 * @date: 2025.12.04
 * @description: 资产路由模块
 * @func: 已完成
 */
package router

import (
	"neomaster/internal/pkg/logger"

	"github.com/gin-gonic/gin"
)

func (r *Router) setupAssetRoutes(v1 *gin.RouterGroup) {
	assetGroup := v1.Group("/asset")

	// 使用 JWT 中间件保护
	if r.middlewareManager != nil {
		assetGroup.Use(r.middlewareManager.GinJWTAuthMiddleware())
		assetGroup.Use(r.middlewareManager.GinUserActiveMiddleware())
	}

	{
		// 原始资产管理
		rawAssets := assetGroup.Group("/raw-assets")
		{
			rawAssets.POST("", r.assetRawHandler.CreateRawAsset)                   // 创建原始资产
			rawAssets.GET("/:id", r.assetRawHandler.GetRawAsset)                   // 获取原始资产详情
			rawAssets.PATCH("/:id/status", r.assetRawHandler.UpdateRawAssetStatus) // 更新原始资产状态
			rawAssets.GET("", r.assetRawHandler.ListRawAssets)                     // 获取原始资产列表

			// 原始资产标签管理
			rawAssets.GET("/:id/tags", r.assetRawHandler.GetRawAssetTags)              // 获取原始资产标签
			rawAssets.POST("/:id/tags", r.assetRawHandler.AddRawAssetTag)              // 添加原始资产标签
			rawAssets.DELETE("/:id/tags/:tag_id", r.assetRawHandler.RemoveRawAssetTag) // 删除原始资产标签
		}

		// 待处理网段管理
		rawNetworks := assetGroup.Group("/raw-networks")
		{
			rawNetworks.POST("", r.assetRawHandler.CreateRawNetwork)              // 创建待处理网段
			rawNetworks.GET("/:id", r.assetRawHandler.GetRawNetwork)              // 获取待处理网段详情
			rawNetworks.POST("/:id/approve", r.assetRawHandler.ApproveRawNetwork) // 批准待处理网段
			rawNetworks.POST("/:id/reject", r.assetRawHandler.RejectRawNetwork)   // 拒绝待处理网段
			rawNetworks.GET("", r.assetRawHandler.ListRawNetworks)                // 获取待处理网段列表

			// 待处理网段标签管理
			rawNetworks.GET("/:id/tags", r.assetRawHandler.GetRawNetworkTags)              // 获取待处理网段标签
			rawNetworks.POST("/:id/tags", r.assetRawHandler.AddRawNetworkTag)              // 添加待处理网段标签
			rawNetworks.DELETE("/:id/tags/:tag_id", r.assetRawHandler.RemoveRawNetworkTag) // 删除待处理网段标签
		}

		// 网段管理
		networks := assetGroup.Group("/networks")
		{
			networks.POST("", r.assetNetworkHandler.CreateNetwork)                     // 创建网段
			networks.GET("/:id", r.assetNetworkHandler.GetNetwork)                     // 获取网段详情
			networks.PUT("/:id", r.assetNetworkHandler.UpdateNetwork)                  // 更新网段
			networks.DELETE("/:id", r.assetNetworkHandler.DeleteNetwork)               // 删除网段
			networks.GET("", r.assetNetworkHandler.ListNetworks)                       // 获取网段列表
			networks.PATCH("/:id/scan-status", r.assetNetworkHandler.UpdateScanStatus) // 更新网段扫描状态

			// 网段标签管理
			networks.GET("/:id/tags", r.assetNetworkHandler.GetNetworkTags)              // 获取网段标签
			networks.POST("/:id/tags", r.assetNetworkHandler.AddNetworkTag)              // 添加网段标签
			networks.DELETE("/:id/tags/:tag_id", r.assetNetworkHandler.RemoveNetworkTag) // 删除网段标签
		}

		// 主机资产管理
		hosts := assetGroup.Group("/hosts")
		{
			hosts.POST("", r.assetHostHandler.CreateHost)       // 创建主机
			hosts.GET("/:id", r.assetHostHandler.GetHost)       // 获取主机详情
			hosts.PUT("/:id", r.assetHostHandler.UpdateHost)    // 更新主机
			hosts.DELETE("/:id", r.assetHostHandler.DeleteHost) // 删除主机
			hosts.GET("", r.assetHostHandler.ListHosts)         // 获取主机列表

			// 主机服务列表
			hosts.GET("/:id/services", r.assetHostHandler.ListServicesByHost)

			// 主机标签管理
			hosts.GET("/:id/tags", r.assetHostHandler.GetHostTags)              // 获取主机标签
			hosts.POST("/:id/tags", r.assetHostHandler.AddHostTag)              // 添加主机标签
			hosts.DELETE("/:id/tags/:tag_id", r.assetHostHandler.RemoveHostTag) // 删除主机标签

			// 主机服务标签管理
			services := hosts.Group("/:id/services")
			{
				services.GET("/:service_id/tags", r.assetHostHandler.GetServiceTags)              // 获取服务标签
				services.POST("/:service_id/tags", r.assetHostHandler.AddServiceTag)              // 添加服务标签
				services.DELETE("/:service_id/tags/:tag_id", r.assetHostHandler.RemoveServiceTag) // 删除服务标签
			}
		}

		// Web资产管理
		webs := assetGroup.Group("/webs")
		{
			webs.POST("", r.assetWebHandler.CreateWeb)       // 创建Web资产
			webs.GET("/:id", r.assetWebHandler.GetWeb)       // 获取Web资产详情
			webs.PUT("/:id", r.assetWebHandler.UpdateWeb)    // 更新Web资产
			webs.DELETE("/:id", r.assetWebHandler.DeleteWeb) // 删除Web资产
			webs.GET("", r.assetWebHandler.ListWebs)         // 获取Web资产列表

			// Web详细信息
			webs.GET("/:id/detail", r.assetWebHandler.GetWebDetail)  // 获取Web详细信息
			webs.PUT("/:id/detail", r.assetWebHandler.SaveWebDetail) // 保存Web详细信息

			// Web标签管理
			webs.GET("/:id/tags", r.assetWebHandler.GetWebTags)              // 获取Web资产标签
			webs.POST("/:id/tags", r.assetWebHandler.AddWebTag)              // 添加Web资产标签
			webs.DELETE("/:id/tags/:tag_id", r.assetWebHandler.RemoveWebTag) // 删除Web资产标签
		}

		// 资产策略管理
		policies := assetGroup.Group("/policies")
		{
			// 白名单管理
			whitelists := policies.Group("/whitelists")
			{
				whitelists.POST("", r.assetPolicyHandler.CreateWhitelist)       // 创建白名单
				whitelists.GET("/:id", r.assetPolicyHandler.GetWhitelist)       // 获取白名单详情
				whitelists.PUT("/:id", r.assetPolicyHandler.UpdateWhitelist)    // 更新白名单
				whitelists.DELETE("/:id", r.assetPolicyHandler.DeleteWhitelist) // 删除白名单
				whitelists.GET("", r.assetPolicyHandler.ListWhitelists)         // 获取白名单列表

				// 白名单标签管理
				whitelists.GET("/:id/tags", r.assetPolicyHandler.GetWhitelistTags)              // 获取白名单标签
				whitelists.POST("/:id/tags", r.assetPolicyHandler.AddWhitelistTag)              // 添加白名单标签
				whitelists.DELETE("/:id/tags/:tag_id", r.assetPolicyHandler.RemoveWhitelistTag) // 删除白名单标签
			}

			// 跳过策略管理
			skipPolicies := policies.Group("/skip-policies")
			{
				skipPolicies.POST("", r.assetPolicyHandler.CreateSkipPolicy)       // 创建跳过策略
				skipPolicies.GET("/:id", r.assetPolicyHandler.GetSkipPolicy)       // 获取跳过策略详情
				skipPolicies.PUT("/:id", r.assetPolicyHandler.UpdateSkipPolicy)    // 更新跳过策略
				skipPolicies.DELETE("/:id", r.assetPolicyHandler.DeleteSkipPolicy) // 删除跳过策略
				skipPolicies.GET("", r.assetPolicyHandler.ListSkipPolicies)        // 获取跳过策略列表

				// 跳过策略标签管理
				skipPolicies.GET("/:id/tags", r.assetPolicyHandler.GetSkipPolicyTags)              // 获取跳过策略标签
				skipPolicies.POST("/:id/tags", r.assetPolicyHandler.AddSkipPolicyTag)              // 添加跳过策略标签
				skipPolicies.DELETE("/:id/tags/:tag_id", r.assetPolicyHandler.RemoveSkipPolicyTag) // 删除跳过策略标签
			}
		}

		// 漏洞资产管理
		vulns := assetGroup.Group("/vulns")
		{
			// 漏洞情报管理
			vulns.POST("", r.assetVulnHandler.CreateVuln)       // 创建漏洞
			vulns.GET("/:id", r.assetVulnHandler.GetVuln)       // 获取漏洞详情
			vulns.PUT("/:id", r.assetVulnHandler.UpdateVuln)    // 更新漏洞信息
			vulns.DELETE("/:id", r.assetVulnHandler.DeleteVuln) // 删除漏洞
			vulns.GET("", r.assetVulnHandler.ListVulns)         // 获取漏洞列表

			// 漏洞标签管理
			vulns.GET("/:id/tags", r.assetVulnHandler.GetVulnTags)              // 获取漏洞标签
			vulns.POST("/:id/tags", r.assetVulnHandler.AddVulnTag)              // 添加漏洞标签
			vulns.DELETE("/:id/tags/:tag_id", r.assetVulnHandler.RemoveVulnTag) // 删除漏洞标签

			// PoC管理
			vulns.POST("/pocs", r.assetVulnHandler.CreatePoc)         // 创建PoC
			vulns.GET("/pocs/:id", r.assetVulnHandler.GetPoc)         // 获取PoC详情
			vulns.PUT("/pocs/:id", r.assetVulnHandler.UpdatePoc)      // 更新PoC
			vulns.DELETE("/pocs/:id", r.assetVulnHandler.DeletePoc)   // 删除PoC
			vulns.GET("/:id/pocs", r.assetVulnHandler.ListPocsByVuln) // 获取漏洞关联的PoC列表

			// PoC标签管理
			vulns.GET("/pocs/:id/tags", r.assetVulnHandler.GetPocTags)              // 获取PoC标签
			vulns.POST("/pocs/:id/tags", r.assetVulnHandler.AddPocTag)              // 添加PoC标签
			vulns.DELETE("/pocs/:id/tags/:tag_id", r.assetVulnHandler.RemovePocTag) // 删除PoC标签
		}

		// 指纹资产管理 - CMS指纹规则
		fingers := assetGroup.Group("/fingers")
		{
			// 指纹规则管理
			fingers.POST("", r.assetFingerCmsHandler.CreateFingerRule)                   // 创建指纹规则
			fingers.GET("/:id", r.assetFingerCmsHandler.GetFingerRule)                   // 获取指纹规则详情
			fingers.PUT("/:id", r.assetFingerCmsHandler.UpdateFingerRule)                // 更新指纹规则
			fingers.PATCH("/:id/status", r.assetFingerCmsHandler.UpdateFingerRuleStatus) // 更新指纹规则状态
			fingers.DELETE("/:id", r.assetFingerCmsHandler.DeleteFingerRule)             // 删除指纹规则
			fingers.GET("", r.assetFingerCmsHandler.ListFingerRules)                     // 获取指纹规则列表
			// 指纹规则标签管理
			fingers.GET("/:id/tags", r.assetFingerCmsHandler.GetFingerRuleTags)              // 获取指纹规则标签
			fingers.POST("/:id/tags", r.assetFingerCmsHandler.AddFingerRuleTag)              // 添加指纹规则标签
			fingers.DELETE("/:id/tags/:tag_id", r.assetFingerCmsHandler.RemoveFingerRuleTag) // 删除指纹规则标签
		}

		// 指纹资产管理 - CPE指纹规则
		cpes := assetGroup.Group("/cpes")
		{
			cpes.POST("", r.assetFingerServiceHandler.CreateCPERule)                   // 创建CPE指纹规则
			cpes.GET("/:id", r.assetFingerServiceHandler.GetCPERule)                   // 获取CPE指纹规则详情
			cpes.PUT("/:id", r.assetFingerServiceHandler.UpdateCPERule)                // 更新CPE指纹规则
			cpes.PATCH("/:id/status", r.assetFingerServiceHandler.UpdateCPERuleStatus) // 更新CPE指纹规则状态
			cpes.DELETE("/:id", r.assetFingerServiceHandler.DeleteCPERule)             // 删除CPE指纹规则
			cpes.GET("", r.assetFingerServiceHandler.ListCPERules)                     // 获取CPE指纹规则列表
			// CPE指纹规则标签管理
			cpes.GET("/:id/tags", r.assetFingerServiceHandler.GetCPERuleTags)              // 获取CPE指纹规则标签
			cpes.POST("/:id/tags", r.assetFingerServiceHandler.AddCPERuleTag)              // 添加CPE指纹规则标签
			cpes.DELETE("/:id/tags/:tag_id", r.assetFingerServiceHandler.RemoveCPERuleTag) // 删除CPE指纹规则标签
		}

		// 指纹库规则管理 (Import/Export/Version/Rollback)
		fingerprintRules := assetGroup.Group("/fingerprint/rules")
		{
			// 版本与状态
			fingerprintRules.GET("/version", r.assetFingerprintRuleHandler.GetVersion)  // 获取规则库版本
			fingerprintRules.GET("/backups", r.assetFingerprintRuleHandler.ListBackups) // 获取备份列表

			// 核心操作
			fingerprintRules.GET("/export", r.assetFingerprintRuleHandler.ExportRules)      // 导出规则库
			fingerprintRules.POST("/import", r.assetFingerprintRuleHandler.ImportRules)     // 导入规则库
			fingerprintRules.POST("/rollback", r.assetFingerprintRuleHandler.RollbackRules) // 回滚规则库

			// 发布 (Admin) - 将 DB 中的规则同步到 Agent 下载目录
			// 指纹资产发生变更后，需要触发发布操作，系统才会将最新规则同步到 Agent 下载目录，Agent 才会生效
			fingerprintRules.POST("/publish", r.assetFingerprintRuleHandler.PublishRules)
		}

		// 统一资产视图
		unified := assetGroup.Group("/unified")
		{
			unified.POST("", r.assetUnifiedHandler.CreateUnifiedAsset)        // 创建统一资产
			unified.POST("/upsert", r.assetUnifiedHandler.UpsertUnifiedAsset) // 插入或更新统一资产
			unified.GET("/:id", r.assetUnifiedHandler.GetUnifiedAsset)        // 获取统一资产详情
			unified.PUT("/:id", r.assetUnifiedHandler.UpdateUnifiedAsset)     // 更新统一资产
			unified.DELETE("/:id", r.assetUnifiedHandler.DeleteUnifiedAsset)  // 删除统一资产
			unified.GET("", r.assetUnifiedHandler.ListUnifiedAssets)          // 获取统一资产列表

			// 统一资产标签管理
			unified.GET("/:id/tags", r.assetUnifiedHandler.GetUnifiedAssetTags)              // 获取统一资产标签
			unified.POST("/:id/tags", r.assetUnifiedHandler.AddUnifiedAssetTag)              // 添加统一资产标签
			unified.DELETE("/:id/tags/:tag_id", r.assetUnifiedHandler.RemoveUnifiedAssetTag) // 删除统一资产标签
		}

		// 资产扫描记录管理
		scans := assetGroup.Group("/scans")
		{
			scans.POST("", r.assetScanHandler.CreateScan)                                 // 创建扫描记录
			scans.GET("/:id", r.assetScanHandler.GetScan)                                 // 获取扫描记录详情
			scans.PUT("/:id", r.assetScanHandler.UpdateScan)                              // 更新扫描记录
			scans.DELETE("/:id", r.assetScanHandler.DeleteScan)                           // 删除扫描记录
			scans.GET("", r.assetScanHandler.ListScans)                                   // 获取扫描记录列表
			scans.GET("/latest/:network_id", r.assetScanHandler.GetLatestScanByNetworkID) // 获取指定网络ID的最新扫描记录
		}

		// ETL 错误管理(资产清理系统 - 死信队列DB管理)
		etlErrors := assetGroup.Group("/etl/errors")
		{
			etlErrors.GET("", r.etlErrorHandler.ListErrors)            // 获取错误列表
			etlErrors.GET("/:id", r.etlErrorHandler.GetError)          // 获取错误详情
			etlErrors.POST("/replay", r.etlErrorHandler.TriggerReplay) // 触发重放
		}

		// poc 管理(预留) - 和 指纹库规则管理 结构类似 同时提供给 Agent 端下载
		// pocRules := assetGroup.Group("/poc/rules")
		// {
		// 	// CRUD 操作
		// 	pocRules.POST("", r.assetPocRuleHandler.CreatePocRule)                   // 创建POC规则
		// 	pocRules.GET("/:id", r.assetPocRuleHandler.GetPocRule)                   // 获取POC规则详情
		// 	pocRules.PUT("/:id", r.assetPocRuleHandler.UpdatePocRule)                // 更新POC规则
		// 	pocRules.PATCH("/:id/status", r.assetPocRuleHandler.UpdatePocRuleStatus) // 更新POC规则状态
		// 	pocRules.DELETE("/:id", r.assetPocRuleHandler.DeletePocRule)             // 删除POC规则
		// 	pocRules.GET("", r.assetPocRuleHandler.ListPocRules)                     // 获取POC规则列表
		// 	// POC规则标签管理
		// 	pocRules.GET("/:id/tags", r.assetPocRuleHandler.GetPocRuleTags)              // 获取POC规则标签
		// 	pocRules.POST("/:id/tags", r.assetPocRuleHandler.AddPocRuleTag)              // 添加POC规则标签
		// 	pocRules.DELETE("/:id/tags/:tag_id", r.assetPocRuleHandler.RemovePocRuleTag) // 删除POC规则标签
		// 	// 版本与状态
		// 	pocRules.GET("/version", r.assetPocRuleHandler.GetVersion)  // 获取POC规则库版本
		// 	pocRules.GET("/backups", r.assetPocRuleHandler.ListBackups) // 获取POC规则库备份列表
		// 	// 核心操作
		// 	pocRules.GET("/export", r.assetPocRuleHandler.ExportRules)      // 导出POC规则库
		// 	pocRules.POST("/import", r.assetPocRuleHandler.ImportRules)     // 导入POC规则库
		// 	pocRules.POST("/rollback", r.assetPocRuleHandler.RollbackRules) // 回滚POC规则库

		// 	// POC 发布 - 将 DB 中的规则同步到 Agent 下载目录
		// 	pocRules.POST("/publish", r.assetPocRuleHandler.PublishPocRule) // 发布POC规则
		// }

	}

	logger.WithFields(map[string]interface{}{
		"path": "router.asset",
		"func": "setupAssetRoutes",
	}).Info("资产管理路由注册完成")
}

// =========================================================================================
// Future Architecture Planning: POC & WebShell Rules
// =========================================================================================
// 为了保持架构的统一性，POC (Proof of Concept) 和 WebShell 规则管理也将归类于资产管理模块。
// 建议在未来版本中实现以下路由结构：
//
// 1. POC 规则管理 (Asset Domain)
//    - 路由组: /api/v1/asset/poc
//    - 功能点:
//      * 发布: POST /api/v1/asset/poc/rules/publish (生成 neoscan_poc_rules.json 或 .zip)
//      * 下载: GET /api/v1/agent/rules/poc (供 Agent 下载)
//
// 2. WebShell 规则管理 (Asset Domain)
//    - 路由组: /api/v1/asset/webshell
//    - 功能点:
//      * 发布: POST /api/v1/asset/webshell/rules/publish
//      * 下载: GET /api/v1/agent/rules/webshell
//
// 3. 病毒库/YARA 规则管理 (Asset Domain)
//    - 路由组: /api/v1/asset/virus
//
// 这种设计遵循"大资产"概念，将所有扫描规则视为资产检测的一部分。
// =========================================================================================
