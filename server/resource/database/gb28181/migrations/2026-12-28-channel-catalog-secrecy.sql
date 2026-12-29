SET @ddl := IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'gb_channel' AND COLUMN_NAME = 'secrecy') = 0,
  'ALTER TABLE `gb_channel` ADD COLUMN `secrecy` smallint NULL COMMENT ''目录上报的保密属性''',
  'SELECT 1'
);
PREPARE catalog_attr_stmt FROM @ddl;
EXECUTE catalog_attr_stmt;
DEALLOCATE PREPARE catalog_attr_stmt;
