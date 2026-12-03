-- NeoScan 测试数据插入脚本
-- 数据库: neoscan_dev
-- 版本: MySQL 8.0
-- 生成时间: 2025-09-13
-- 说明: 为测试目的向数据库中添加测试数据，每个表添加10条记录

-- 使用数据库
USE `neoscan_dev`;

-- 插入测试用户数据 (10条)
INSERT INTO `users` (`username`, `email`, `password`, `password_v`, `nickname`, `avatar`, `phone`, `remark`, `status`) VALUES
('testuser1', 'testuser1@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户1', 'https://example.com/avatar1.jpg', '13800000001', '测试账户1', 1),
('testuser2', 'testuser2@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户2', 'https://example.com/avatar2.jpg', '13800000002', '测试账户2', 1),
('testuser3', 'testuser3@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户3', 'https://example.com/avatar3.jpg', '13800000003', '测试账户3', 1),
('testuser4', 'testuser4@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户4', 'https://example.com/avatar4.jpg', '13800000004', '测试账户4', 1),
('testuser5', 'testuser5@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户5', 'https://example.com/avatar5.jpg', '13800000005', '测试账户5', 1),
('testuser6', 'testuser6@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 2, '测试用户6', 'https://example.com/avatar6.jpg', '13800000006', '测试账户6', 1),
('testuser7', 'testuser7@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户7', 'https://example.com/avatar7.jpg', '13800000007', '测试账户7', 0),
('testuser8', 'testuser8@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户8', 'https://example.com/avatar8.jpg', '13800000008', '测试账户8', 1),
('testuser9', 'testuser9@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 3, '测试用户9', 'https://example.com/avatar9.jpg', '13800000009', '测试账户9', 1),
('testuser10', 'testuser10@example.com', '$argon2id$v=19$m=65536,t=3,p=2$lMamQlbNnoIXZfszn4jWqw$zVTokU4nXju4CdOR1bH5ABOMbaEagr8mTXrhAh/p0kQ', 1, '测试用户10', 'https://example.com/avatar10.jpg', '13800000010', '测试账户10', 1);

-- 插入测试用户角色关联数据 (10条)
-- 为测试用户分配不同角色 (使用实际的角色ID)
INSERT INTO `user_roles` (`user_id`, `role_id`) VALUES
(2, 10),  -- testuser1 -> auditor
(3, 11),  -- testuser2 -> manager
(4, 12),  -- testuser3 -> supervisor
(5, 13),  -- testuser4 -> support
(6, 14),  -- testuser5 -> analyst
(7, 15),  -- testuser6 -> editor
(8, 16),  -- testuser7 -> viewer
(9, 8),   -- testuser8 -> tester
(10, 9),  -- testuser9 -> operator
(11, 10); -- testuser10 -> auditor

-- 插入测试角色权限关联数据 (10条)
-- 为新角色分配相关权限 (使用实际的角色ID和权限ID)
INSERT INTO `role_permissions` (`role_id`, `permission_id`) VALUES
(10, 21),  -- auditor -> user:import
(11, 22),  -- manager -> user:export
(12, 23),  -- supervisor -> role:assign
(13, 24),  -- support -> permission:grant
(14, 25),  -- analyst -> log:read
(15, 26),  -- editor -> report:generate
(16, 27),  -- viewer -> config:manage
(8, 28),   -- tester -> backup:create
(9, 29),   -- operator -> backup:restore
(10, 30);  -- auditor -> monitor:dashboard

-- 显示数据插入完成信息
SELECT 'NeoScan测试数据插入完成！' as message;
SELECT 'Database: neoscan_dev' as database_info;
SELECT 'Test data inserted: 10 users, 10 user_roles, 10 role_permissions' as data_info;