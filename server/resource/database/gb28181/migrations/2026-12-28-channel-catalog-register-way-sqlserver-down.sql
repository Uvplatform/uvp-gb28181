IF COL_LENGTH(N'dbo.gb_channel', N'register_way') IS NOT NULL
  ALTER TABLE [dbo].[gb_channel] DROP COLUMN [register_way];
