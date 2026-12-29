SET @ddl := IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'gb_cascade_platform' AND COLUMN_NAME = 'directory_options') = 0,
  'ALTER TABLE `gb_cascade_platform` ADD COLUMN `directory_options` LONGTEXT NULL COMMENT ''上级目录发布设置''',
  'SELECT 1'
);
PREPARE catalog_options_stmt FROM @ddl;
EXECUTE catalog_options_stmt;
DEALLOCATE PREPARE catalog_options_stmt;
