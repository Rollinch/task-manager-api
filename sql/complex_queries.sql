-- a) JOIN 3+ tables + aggregation
SELECT
  t.id,
  t.name,
  COUNT(DISTINCT tm.user_id) AS member_count,
  COUNT(CASE WHEN tk.status = 'done' AND tk.updated_at >= NOW() - INTERVAL 7 DAY THEN 1 END) AS done_tasks_last_7_days
FROM teams t
LEFT JOIN team_members tm ON tm.team_id = t.id
LEFT JOIN tasks tk ON tk.team_id = t.id
GROUP BY t.id, t.name;

-- b) Top-3 users by created tasks per team during month
WITH ranked AS (
  SELECT
    tk.team_id,
    tk.created_by,
    COUNT(*) AS created_tasks,
    ROW_NUMBER() OVER (
      PARTITION BY tk.team_id
      ORDER BY COUNT(*) DESC, tk.created_by
    ) AS rn
  FROM tasks tk
  WHERE tk.created_at >= DATE_FORMAT(CURDATE(), '%Y-%m-01')
    AND tk.created_at < DATE_FORMAT(CURDATE() + INTERVAL 1 MONTH, '%Y-%m-01')
  GROUP BY tk.team_id, tk.created_by
)
SELECT * FROM ranked WHERE rn <= 3;

-- c) Find tasks where assignee is not a team member
SELECT tk.*
FROM tasks tk
LEFT JOIN team_members tm
  ON tm.team_id = tk.team_id AND tm.user_id = tk.assignee_id
WHERE tk.assignee_id IS NOT NULL
  AND tm.user_id IS NULL;
