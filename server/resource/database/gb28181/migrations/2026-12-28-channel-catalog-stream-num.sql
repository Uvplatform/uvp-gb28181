SET @ddl := IF(
  (SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'gb_channel' AND COLUMN_NAME = 'stream_num') = 0,
  'ALTER TABLE `gb_channel` ADD COLUMN `stream_num` smallint NULL COMMENT ''目录上报的码流数量''',
  'SELECT 1'
);
PREPARE catalog_attr_stmt FROM @ddl;
EXECUTE catalog_attr_stmt;
DEALLOCATE PREPARE catalog_attr_stmt;
