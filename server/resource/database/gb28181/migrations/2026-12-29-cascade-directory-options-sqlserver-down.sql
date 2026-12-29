IF COL_LENGTH(N'dbo.gb_cascade_platform', N'directory_options') IS NOT NULL
  ALTER TABLE [dbo].[gb_cascade_platform] DROP COLUMN [directory_options];
