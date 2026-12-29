ALTER TABLE "gb_channel" ADD COLUMN "register_way" INTEGER NULL CHECK ("register_way" IS NULL OR typeof("register_way") = 'integer');
