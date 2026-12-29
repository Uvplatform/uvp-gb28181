IF COL_LENGTH(N'dbo.gb_channel', N'stream_num') IS NULL
  ALTER TABLE [dbo].[gb_channel] ADD [stream_num] SMALLINT NULL;
