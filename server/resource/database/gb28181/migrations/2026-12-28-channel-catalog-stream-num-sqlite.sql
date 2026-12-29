ALTER TABLE "gb_channel" ADD COLUMN "stream_num" INTEGER NULL CHECK ("stream_num" IS NULL OR typeof("stream_num") = 'integer');
