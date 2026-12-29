SET @ddl := IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'gb_channel' AND COLUMN_NAME = 'download_speed') = 0,
  'ALTER TABLE `gb_channel` ADD COLUMN `download_speed` varchar(64) NULL COMMENT ''目录上报的下载倍速档位''',
  'SELECT 1'
);
PREPARE catalog_attr_stmt FROM @ddl;
EXECUTE catalog_attr_stmt;
DEALLOCATE PREPARE catalog_attr_stmt;
