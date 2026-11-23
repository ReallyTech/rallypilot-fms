-- Match labels are English, as displays and other software read them. Labels
-- stored before this were Chinese: 練習 n, 資格 n, and 決賽 for the final.
UPDATE matches SET label = 'Practice ' || number WHERE match_type = 'practice';
UPDATE matches SET label = 'Qualification ' || number WHERE match_type = 'qualification';
UPDATE matches SET label = replace(label, '決賽', 'Final') WHERE match_type = 'playoff';
UPDATE playoff_bracket SET document = replace(document, '"label":"決賽"', '"label":"Final"');
