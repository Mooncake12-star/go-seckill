-- GORM AutoMigrate creates all tables on API startup (users, products,
-- seckill_activities, orders). This script only pins the charset so that
-- Chinese product names are stored correctly.
CREATE DATABASE IF NOT EXISTS seckill
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;

USE seckill;
