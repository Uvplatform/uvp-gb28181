IF COL_LENGTH(N'dbo.gb_channel', N'download_speed') IS NOT NULL
  ALTER TABLE [dbo].[gb_channel] DROP COLUMN [download_speed];
