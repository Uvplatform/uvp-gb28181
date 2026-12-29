IF COL_LENGTH(N'dbo.gb_channel', N'download_speed') IS NULL
  ALTER TABLE [dbo].[gb_channel] ADD [download_speed] NVARCHAR(64) NULL;
