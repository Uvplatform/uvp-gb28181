IF COL_LENGTH(N'dbo.gb_channel', N'stream_num') IS NOT NULL
  ALTER TABLE [dbo].[gb_channel] DROP COLUMN [stream_num];
