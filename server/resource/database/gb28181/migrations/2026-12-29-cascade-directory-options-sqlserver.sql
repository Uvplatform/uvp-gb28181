IF COL_LENGTH(N'dbo.gb_cascade_platform', N'directory_options') IS NULL
  ALTER TABLE [dbo].[gb_cascade_platform] ADD [directory_options] NVARCHAR(MAX) NULL;
