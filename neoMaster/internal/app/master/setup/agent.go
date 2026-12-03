package setup

import (
	"context"
	"neomaster/internal/config"
	agentHandler "neomaster/internal/handler/agent"
	"neomaster/internal/pkg/logger"
	agentRepo "neomaster/internal/repo/mysql/agent"
	agentService "neomaster/internal/service/agent"
	"neomaster/internal/service/tag_system"

	"gorm.io/gorm"
)

// BuildAgentModule 构建 Agent 管理模块
// 责任边界：
// - 初始化 Agent 相关的仓库与服务（Manager/Monitor/Config）。
// - 聚合为统一的 AgentHandler（内部组合上述服务），供 router_manager 进行路由注册。
// - setup 层仅负责“依赖装配”，不在此处编写业务逻辑，实现与测试保持在各自的 package 中。
//
// 参数：
// - db：数据库连接（gorm.DB），用于构建 AgentRepository（基于 gorm）。
// - tagService: 标签服务，用于 Agent 标签管理。
//
// 返回：
// - *AgentModule：聚合后的 Agent 模块输出（包含 Handler 与具体 Service）。
func BuildAgentModule(db *gorm.DB, cfg *config.Config, tagService tag_system.TagService) *AgentModule {
	// 结构化日志：记录模块初始化关键步骤，便于问题定位与审计
	logger.WithFields(map[string]interface{}{
		"path":      "internal.app.master.setup.agent.BuildAgentModule",
		"operation": "setup",
		"option":    "setup.agent.begin",
		"func_name": "setup.agent.BuildAgentModule",
	}).Info("开始构建 Agent 管理模块")

	// 1) 初始化仓库（统一由 gorm 管理数据库连接与事务）
	agentRepository := agentRepo.NewAgentRepository(db)
	// TaskRepository 现由 Orchestrator 模块管理，Agent 模块仅做 Agent 本身管理

	// 2) 初始化服务（遵循 Handler → Service → Repository 层级调用约束）
	managerService := agentService.NewAgentManagerService(cfg, agentRepository, tagService)
	updateService := agentService.NewAgentUpdateService(cfg)
	monitorService := agentService.NewAgentMonitorService(agentRepository, tagService, updateService) // 注入 updateService
	configService := agentService.NewAgentConfigService(agentRepository)
	// AgentTaskService 已移至 Orchestrator 模块

	// 执行系统标签初始化与同步 (Bootstrap & Sync)
	// 确保 Agent 能力标签体系就绪
	ctx := context.Background()
	if err := managerService.SyncScanTypesToTags(ctx); err != nil {
		// 记录错误但不中断启动，避免因标签系统小问题导致服务完全不可用
		// 遵循"实用主义"，服务能跑起来比完美更重要
		logger.LogBusinessError(err, "", 0, "", "BuildAgentModule", "SyncScanTypesToTags", map[string]interface{}{
			"operation": "bootstrap_tags",
		})
	} else {
		logger.LogInfo("Agent能力标签同步完成", "", 0, "", "BuildAgentModule", "SyncScanTypesToTags", nil)
	}

	// 3) 聚合处理器（控制器）：分组功能已合并到 ManagerService 内部
	agentHandler := agentHandler.NewAgentHandler(
		managerService,
		monitorService,
		configService,
		updateService,
		// taskService, // 已移除
	)

	// 4) 聚合输出模块，便于路由层与其他模块按需使用
	module := &AgentModule{
		AgentHandler:    agentHandler,
		ManagerService:  managerService,
		MonitorService:  monitorService,
		ConfigService:   configService,
		UpdateService:   updateService,
		AgentRepository: agentRepository,
	}

	logger.WithFields(map[string]interface{}{
		"path":      "internal.app.master.setup.agent.BuildAgentModule",
		"operation": "setup",
		"option":    "setup.agent.done",
		"func_name": "setup.agent.BuildAgentModule",
	}).Info("Agent 管理模块构建完成")

	return module
}
